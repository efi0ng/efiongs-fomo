package landing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Where a run's files are on the pod.
const (
	jobFile    = "/root/.ci/job.json" // root's: its folder is 0700, and the tests run as another user
	podCistore = "/usr/local/bin/cistore"
	jobDir     = "/work/job-logs" // the folder the pod's scripts build from the run's files, whole
)

const (
	writtenWait = 30  // seconds the end of a run waits for the written event of result.json
	resultWait  = 600 // seconds a lost connection waits for it
)

var (
	jobID    = regexp.MustCompile(`^[a-z0-9-]{1,64}$`) // what the broker accepts as a job id
	safeName = regexp.MustCompile(`^[A-Za-z0-9._+=,@~-]+(/[A-Za-z0-9._+=,@~-]+)*$`)
)

// podLogs is one run's logs: how the pod's job folder reaches ci-logs without the pod or the branch's code holding the
// bucket key. The job's token goes to root's path on the pod as an upload's input, never in a command, a line or the
// suite's environment; the pod's own scripts upload the folder with it. With no token, or no written event for
// result.json by the end, the folder is copied back over SSH (links and paths outside it refused) and uploaded from here.
// Every failure here is one line and the run goes on.
type podLogs struct {
	kind, runID string
	say         func(string)
	store       Store
	pod         podssh.Pod
	podBinary   string // the cistore program for the pod
	hasToken    bool
	notes       []string // short words for the result: what went wrong with the logs, never a value
}

func (l *podLogs) prefix() string { return l.kind + "/" + l.runID }

func words(err error) string {
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

// start asks for the job's token and copies it, with the pod's cistore, to the pod. One line and no token when it fails.
func (l *podLogs) start(ctx context.Context) {
	err := func() error {
		if !jobID.MatchString(l.runID) {
			return fmt.Errorf("%s is not a job id the broker takes", l.runID)
		}
		binary, err := os.ReadFile(l.podBinary)
		if err != nil {
			return fmt.Errorf("the cistore program for the pod cannot be read: %w", err)
		}
		private, err := os.MkdirTemp("", "job-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(private)
		tokenFile := filepath.Join(private, "job.json")
		if err := l.store.Token(ctx, l.kind, l.runID, tokenFile); err != nil {
			return err
		}
		token, err := os.ReadFile(tokenFile)
		if err != nil {
			return err
		}
		for _, step := range []struct {
			path string
			data []byte
			mode string
		}{{podCistore, binary, "755"}, {jobFile, token, "600"}} {
			if step.path == jobFile {
				if err := l.run(ctx, "mkdir -p "+podssh.Quote(path.Dir(jobFile))+" && chmod 700 "+podssh.Quote(path.Dir(jobFile))); err != nil {
					return err
				}
			}
			if err := l.pod.Upload(ctx, step.path, step.data); err != nil {
				return err
			}
			if err := l.run(ctx, "chmod "+step.mode+" "+step.path); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil { // any failure (no login, no program, a refused token, a lost connection): the run goes on without
		l.notes = append(l.notes, fmt.Sprintf("no job token (%s); the logs were uploaded from the runner", words(err)))
		l.say(fmt.Sprintf("No job token (%s): this run's logs are copied back and uploaded from here instead.", words(err)))
		return
	}
	l.hasToken = true
}

// run is one short command on the pod.
func (l *podLogs) run(ctx context.Context, command string) error {
	_, err := l.pod.Client.Run(ctx, l.pod.Target, l.pod.HostKey, command, nil)
	return err
}

func (l *podLogs) written(ctx context.Context, seconds int) bool {
	if !l.hasToken {
		return false
	}
	sha, err := l.store.Written(ctx, l.prefix()+"/result.json", seconds)
	return err == nil && sha != ""
}

// copyBack copies the pod's job folder into folder over SSH: regular files only, each by a name inside it (a link, a name
// with .. or an odd character is refused and said). It returns the names copied.
func (l *podLogs) copyBack(ctx context.Context, folder string) ([]string, error) {
	// nothing is listed unless the folder is, with every ancestor, a real directory: readlink -f of a link is not its own path
	listing, err := l.pod.Client.Run(ctx, l.pod.Target, l.pod.HostKey, fmt.Sprintf(
		`[ "$(readlink -f %s)" = %s ] && find -P %s -mindepth 1 \( -type f -o -type l \) -printf '%%y\t%%P\n' || true`, jobDir, jobDir, jobDir), nil)
	if err != nil {
		return nil, err
	}
	var copied []string
	for _, line := range strings.Split(listing, "\n") {
		if line == "" {
			continue
		}
		kind, name, _ := strings.Cut(line, "\t")
		if kind != "f" || !safeName.MatchString(name) || hasDots(name) {
			l.say(fmt.Sprintf("The pod's job folder has %q, which is not a plain file inside it: not copied.", name))
			continue
		}
		target := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return copied, err
		}
		if err := downloadFile(ctx, l.pod, jobDir+"/"+name, target); err != nil {
			return copied, err
		}
		copied = append(copied, name)
	}
	return copied, nil
}

func hasDots(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == "." || part == ".." {
			return true
		}
	}
	return false
}

// downloadFile copies a file of the pod to dest. A connection that breaks leaves an error, never a file taken for whole.
func downloadFile(ctx context.Context, pod podssh.Pod, remote, dest string) error {
	var out bytes.Buffer
	code, err := pod.Exec(ctx, "cat "+podssh.Quote(remote), nil, &out)
	if err == nil && code != 0 {
		err = fmt.Errorf("cat %s ended with exit status %d", remote, code)
	}
	if err != nil {
		return err
	}
	return os.WriteFile(dest, out.Bytes(), 0o644)
}

// uploadFromHere is the fallback: the pod's folder copied back and uploaded as the pod would have. True when it was
// uploaded; one line when not.
func (l *podLogs) uploadFromHere(ctx context.Context, folder string) bool {
	err := func() error {
		copied, err := l.copyBack(ctx, folder)
		if err != nil {
			return err
		}
		if len(copied) == 0 {
			return errNothingToCopy
		}
		return l.store.PutDir(ctx, l.prefix(), folder)
	}()
	switch {
	case err == nil:
		return true
	case errors.Is(err, errNothingToCopy):
		l.say("The pod's job folder had no files to copy back.")
	default: // a lost connection, no key, a refused upload: the run's outcome does not depend on it
		l.notes = append(l.notes, fmt.Sprintf("the run's logs could not be uploaded (%s)", words(err)))
		l.say(fmt.Sprintf("The run's logs could not be uploaded to ci-logs from here (%s).", words(err)))
	}
	return false
}

var errNothingToCopy = errors.New("no files to copy back")

// atTheEnd: the run is over and its result is in hand. Without the pod's own upload (no token, or no written event)
// the folder is uploaded from here.
func (l *podLogs) atTheEnd(ctx context.Context, folder string) {
	if !l.written(ctx, writtenWait) {
		l.uploadFromHere(ctx, folder)
	}
}

// afterLoss puts the run's result.json and the other top-level files in folder after a lost connection, and says whether
// there is a result: the file the written event vouches for (get --sha256), else the driver's own upload (the
// connection may be back). Anything else is no result.
func (l *podLogs) afterLoss(ctx context.Context, folder string) bool {
	result := filepath.Join(folder, "result.json")
	if l.hasToken {
		sha, err := l.store.Written(ctx, l.prefix()+"/result.json", resultWait)
		if err == nil && sha != "" {
			err = l.store.Fetch(ctx, l.prefix()+"/result.json", result, sha)
			if err == nil {
				l.others(ctx, folder)
				return true
			}
		}
		if err != nil { // a hash that differs, the broker or the bucket down: not the event's file
			os.Remove(result)
			l.say(fmt.Sprintf("The pod's result.json is not available from ci-logs (%s).", words(err)))
		}
	}
	if !l.uploadFromHere(ctx, folder) {
		return false
	}
	_, err := os.Stat(result)
	return err == nil
}

// others are the run's other top-level files, for the logs kept here; the result decides nothing from them.
func (l *podLogs) others(ctx context.Context, folder string) {
	objects, err := l.store.List(ctx, l.prefix()+"/")
	if err != nil {
		return
	}
	for _, o := range objects {
		name := strings.TrimPrefix(o.Key, l.prefix()+"/")
		if strings.Contains(name, "/") || name == "result.json" || !safeName.MatchString(name) {
			continue
		}
		text, ok, err := l.store.Get(ctx, o.Key)
		if err != nil {
			return
		}
		if ok {
			_ = os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644)
		}
	}
}
