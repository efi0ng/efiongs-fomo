package landing

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// File names between a daemon and the job, in the job's folder.
const (
	RequestName = "landing.json"
	OnceName    = "settings.once.env"
)

var (
	sha      = regexp.MustCompile(`^[0-9a-f]{40}$`)
	refName  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]*$`)
	spendNum = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
)

// Request is landing.json: one pull request's head and base, pinned by the daemon that asked.
type Request struct {
	Job         string `json:"job"`
	Try         int    `json:"try"`
	Head        string `json:"head"`
	Base        string `json:"base"`
	Branch      string `json:"branch"`
	PR          int    `json:"pr"`
	Plan        string `json:"plan"`
	Target      string `json:"target"`
	AcceptFlaky bool   `json:"accept_flaky"`
}

// ReadRequest is the request in dir; ok is false when there is none.
func ReadRequest(dir string) (r Request, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(dir, RequestName))
	if errors.Is(err, fs.ErrNotExist) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, false, fmt.Errorf("%s is not a request: %w", RequestName, err)
	}
	if err := r.Check(); err != nil {
		return r, false, fmt.Errorf("%s: %w", RequestName, err)
	}
	return r, true, nil
}

// Check is why the request is unusable, or nil.
func (r Request) Check() error {
	switch {
	case r.Job == "" || filepath.Base(r.Job) != r.Job:
		return errors.New("no usable job id")
	case !sha.MatchString(r.Head) || !sha.MatchString(r.Base):
		return errors.New("the head or the base is not a commit id")
	case !refName.MatchString(r.Branch) || !refName.MatchString(r.Target):
		return errors.New("the branch or the target is not a branch name")
	}
	return nil
}

// ResultPath is where the job's result for the request goes.
func (r Request) ResultPath(dir string) string { return filepath.Join(dir, r.Job+".json") }

// TakeOnce is the settings a one-run write left for the next run, taken by rename and then deleted before anything
// else happens, so they serve one run and a file written meanwhile is not the one deleted: it waits for the next
// run. A file outside the dotenv subset is refused, already deleted.
func TakeOnce(dir string) (map[string]string, error) {
	path := filepath.Join(dir, OnceName)
	taken := fmt.Sprintf("%s.taking-%d", path, os.Getpid())
	if err := os.Rename(path, taken); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	data, err := os.ReadFile(taken)
	os.Remove(taken)
	if err != nil {
		return nil, err
	}
	return secretfile.Parse(string(data), OnceName)
}
