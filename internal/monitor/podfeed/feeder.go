// Package podfeed keeps the dev pods of this machine in ChatGPT tokens. The Factory's `dev-pod up` pushes the first token and leaves a
// record per pod in the feed folder, the broker login folder the settings name (its feed record); while the monitor is open it pushes a fresh token to each of those
// pods every ten minutes and at its own start, over the same ssh line (the Factory's dev-pod ssh line). This machine alone holds the pods'
// SSH key. Nothing here ends a session or a pod: a session with no fresh token runs until OpenAI refuses it .
// The token goes on ssh's standard input only, never in an argument, a log line or an error.
package podfeed

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

const (
	// Every is how often the pods are fed; MinLife is the life the pushed token has left at least.
	Every   = 10 * time.Minute
	MinLife = 45 * time.Minute

	recordPrefix, recordSuffix = "dev_pod_feed-", ".json"
	knownHostsName             = "dev_pod_known_hosts" // beside the key, as the Factory's dev-pod names it
	pushTimeout                = 90 * time.Second      // the Factory's push timeout
	// settle is how long a new record is kept whatever the pool's list says: the monitor reads the list once a minute, so a pod that
	// `dev-pod up` has just recorded may not be in it yet.
	settle = 10 * time.Minute
)

// Record is a pod's feed record, as the Factory's dev-pod writes it. Receiver is the command that runs the pod's receiver over
// ssh: the path is the writer's alone, and a record without it is skipped.
type Record struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Harness  string `json:"harness"` // passed to the receiver as it is; not checked here, so a record written before PI went still renews
	KeyFile  string `json:"key_file"`
	Receiver string `json:"receiver"`
	// Local marks the fomo-factory account on this PC: no pool lists it, so its record is never deleted for the pool. KnownHosts names the
	// pinned host keys' file (the default is knownHostsName beside the key).
	Local      bool   `json:"local"`
	KnownHosts string `json:"known_hosts"`
}

func (r Record) valid() bool {
	return r.Name != "" && r.Address != "" && r.Port > 0 && r.User != "" && r.KeyFile != "" && r.Receiver != ""
}

// Run runs a program with a time limit and input on its standard input; a negative code is a program that did not start or end in time.
type Run func(timeout time.Duration, input, name string, args ...string) (code int, out string)

// Feeder pushes tokens to the pods of the records in Dir. Everything outside the process is a field, so a test runs none.
type Feeder struct {
	Dir   string                                      // the credentials folder
	Token func(minLife time.Duration) (string, error) // a ChatGPT access token with at least minLife left
	Pool  func() (names []string, ok bool)            // the pods the pool lists; not ok when the list could not be read
	Run   Run
	Log   func(string)
	Now   func() time.Time

	mu    sync.Mutex
	noted map[string]string // the last line logged for each subject, so a failure that goes on is logged once
}

// Loop feeds at once and then every Every until stop closes.
func (f *Feeder) Loop(stop <-chan struct{}) {
	ticker := time.NewTicker(Every)
	defer ticker.Stop()
	for {
		f.Round()
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

// Round is one feeding: the records of pods the pool no longer lists are deleted (a pool that could not be read deletes none), then every
// other pod gets a token, each push on its own with its own time limit, so a pod that does not answer holds up no other. A failed push
// is tried again at the next round.
func (f *Feeder) Round() {
	records := f.live()
	if len(records) == 0 {
		return
	}
	token, err := f.Token(MinLife)
	if err != nil {
		f.note("token", "no token could be pushed to the pods: "+err.Error())
		return
	}
	f.note("token", "")
	var wg sync.WaitGroup
	for _, r := range records {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.push(r, token)
		}()
	}
	wg.Wait()
}

// live reads the records, deletes those of pods the pool no longer lists and returns the rest.
func (f *Feeder) live() []Record {
	files, _ := filepath.Glob(filepath.Join(f.Dir, recordPrefix+"*"+recordSuffix))
	names, listed := f.Pool()
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
	}
	var out []Record
	for _, path := range files {
		var r Record
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &r) != nil || !r.valid() {
			f.note(path, "the feed record "+filepath.Base(path)+" can't be read (it needs name, address, port, user, key_file and receiver)")
			continue
		}
		info, err := os.Stat(path)
		if listed && !r.Local && !known[r.Name] && err == nil && f.Now().Sub(info.ModTime()) > settle {
			if os.Remove(path) == nil {
				f.note(path, "the pod "+r.Name+" is gone from the pool: its feed record is deleted")
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// SSHArgs is the ssh line the Factory's dev-pod uses to the record's target, running command there: the host key is checked
// against the record's known_hosts (or the file beside the key), never accepted on first sight.
func (r Record) SSHArgs(command string) []string {
	known := r.KnownHosts
	if known == "" {
		known = filepath.Join(filepath.Dir(r.KeyFile), knownHostsName)
	}
	return []string{"-i", r.KeyFile, "-p", strconv.Itoa(r.Port), "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", sshopt.KnownHosts(filepath.ToSlash(known)), r.User + "@" + r.Address, command}
}

// ReadRecord is the record named name in the credentials folder dir; an error when it is not there or not one this reader understands.
func ReadRecord(dir, name string) (Record, error) {
	var r Record
	data, err := os.ReadFile(filepath.Join(dir, recordPrefix+name+recordSuffix))
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Record{}, err
	}
	if !r.valid() {
		return Record{}, errors.New("the feed record " + name + " is not complete")
	}
	return r, nil
}

// push puts the token on one pod. The Factory's dev-pod ssh line, then the record's receiver command; the token is the input.
func (f *Feeder) push(r Record, token string) {
	args := r.SSHArgs(r.Receiver)
	input, _ := json.Marshal(struct {
		Harness string `json:"harness"`
		Access  string `json:"access"`
	}{r.Harness, token})
	code, out := f.Run(pushTimeout, string(input)+"\n", "ssh", args...)
	if code == 0 {
		f.note(r.Name, "")
		return
	}
	out = strings.ReplaceAll(out, token, "<token>")
	if r := []rune(out); len(r) > 200 {
		out = string(r[len(r)-200:])
	}
	f.note(r.Name, "the token could not be pushed to "+r.Name+" (exit "+strconv.Itoa(code)+": "+strings.TrimSpace(out)+")")
}

func (f *Feeder) note(subject, text string) {
	f.mu.Lock()
	if f.noted == nil {
		f.noted = map[string]string{}
	}
	same := f.noted[subject] == text
	f.noted[subject] = text
	f.mu.Unlock()
	if text != "" && !same && f.Log != nil {
		f.Log(text)
	}
}
