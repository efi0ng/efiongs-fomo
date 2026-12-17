package devpod

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
)

// The feed record's file name is the Monitor's: its feeder lists the folder for these.
const (
	feedPrefix, feedSuffix = "dev_pod_feed-", ".json"
	// loginReceiver is the program on the pod that takes the Monitor's renewals on its standard input.
	loginTool     = "pod-login"
	loginReceiver = toolDir + loginTool
)

// FeedRecord is what the Monitor needs to renew a machine's ChatGPT login over ssh: the ssh line's parts, the harness (either
// value fills both stores) and the receiver's command. It holds no secret. The field order is the file's. Local marks a
// machine that is no pool pod (a target): the pool never deletes its record.
type FeedRecord struct {
	Name       string `json:"name"`
	Address    string `json:"address"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Harness    string `json:"harness"`
	KeyFile    string `json:"key_file"`
	KnownHosts string `json:"known_hosts"`
	Receiver   string `json:"receiver"`
	Local      bool   `json:"local,omitempty"`
}

func feedPath(c config.Config, name string) string {
	return filepath.Join(config.Path(c.FeedDir), feedPrefix+name+feedSuffix)
}

// writeFeedRecord keeps the pod's record.
func writeFeedRecord(c config.Config, name string, a Access, harness string) error {
	return WriteFeed(c, FeedRecord{Name: name, Address: a.Address, Port: a.Port, User: c.WorkUser, Harness: harness,
		KeyFile: config.Path(c.SSHKeyFile), KnownHosts: config.Path(c.KnownHostsFile), Receiver: loginReceiver})
}

// WriteFeed keeps a machine's record in the feed folder, readable by this user alone; it is written whole and then moved in
// place, so the Monitor never reads half of it.
func WriteFeed(c config.Config, r FeedRecord) error {
	if r.Harness == "claude" {
		r.Harness = "pi" // the receiver fills both stores, whichever the record says
	}
	data, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	path := feedPath(c, r.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// removeFeedRecord ends the renewals of a pod that is dropped; there is none for a pod that never had one.
func removeFeedRecord(c config.Config, name string) {
	if c.FeedDir != "" {
		_ = os.Remove(feedPath(c, name))
	}
}

// PinHostKey puts the pod's host key in the machine's known-hosts file, in place of any earlier line for the same address
// and port, so an ssh line that holds it to that file works.
func PinHostKey(file, address string, port int, hostKey string) error {
	fields := strings.Fields(hostKey)
	if len(fields) < 2 {
		return os.ErrInvalid
	}
	// OpenSSH writes and looks up the bare name for port 22, the bracketed form for any other: "[host]:22" is never matched.
	bracketed := "[" + address + "]:" + strconv.Itoa(port)
	host := bracketed
	if port == 22 {
		host = address
	}
	var kept []string
	if data, err := os.ReadFile(file); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			if line != "" && strings.Fields(line)[0] != host && strings.Fields(line)[0] != bracketed {
				kept = append(kept, line)
			}
		}
	}
	kept = append(kept, host+" "+fields[0]+" "+fields[1])
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}
