package status

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// cistoreState is one call, names only: `cut -s` drops any line without `=`, and a value is never in what comes back.
func (d Deps) cistoreState() string {
	b := d.Box
	return fmt.Sprintf(`echo "state=$(systemctl is-active %s 2>&1 | head -n 1)"
test -x %s && echo bin=yes || echo bin=no
test -e %s && echo seed=yes || echo seed=no
echo names
grep -v '^#' %s 2>/dev/null | cut -d= -f1 -s
`, b.Services.Cistore, b.Program("cistore"), b.IssuerSeed(), b.SecretsFile())
}

// keyNames are the names of the log store's keys, from the project's own file.
func (d Deps) keyNames() (names []string, ok bool) {
	var keys struct {
		Keys struct {
			Endpoint string `toml:"endpoint"`
			Bucket   string `toml:"bucket"`
			KeyID    string `toml:"key_id"`
			Secret   string `toml:"secret"`
		} `toml:"keys"`
	}
	data, err := os.ReadFile(d.Box.CistoreConfigPath())
	if err != nil {
		return nil, false
	}
	if _, err := toml.Decode(string(data), &keys); err != nil {
		return nil, false
	}
	for _, n := range []string{keys.Keys.Endpoint, keys.Keys.Bucket, keys.Keys.KeyID, keys.Keys.Secret} {
		if n != "" {
			names = append(names, n)
		}
	}
	return names, true
}

// cistoreLines are the `serve` line (running, or why not) and the bucket key line (present, or the names missing).
func (d Deps) cistoreLines(ctx context.Context, ip string) []string {
	text, ok := d.ask(ctx, ip, "bash -s", []byte(d.cistoreState()))
	if !ok {
		return []string{"serve: can't tell (no answer from the box)", "bucket key: can't tell (no answer from the box)"}
	}
	head, names, _ := strings.Cut(text, "\nnames\n")
	state := map[string]string{}
	for _, line := range strings.Split(head, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			state[k] = v
		}
	}
	have := map[string]bool{}
	for _, n := range strings.Split(names, "\n") {
		have[strings.TrimSpace(n)] = true
	}
	keys, known := d.keyNames()
	lines := CistoreLines(state, have, d.Box.Secrets.PodOAuth, keys, d.Box.Services.Cistore, d.CommandName)
	if !known {
		lines[1] = "bucket key: can't tell (the file of key names could not be read)"
	}
	return lines
}

// CistoreLines are the two lines from the box's answer: its state words and the key names its secrets file holds.
func CistoreLines(state map[string]string, names map[string]bool, podKeys, bucketKeys []string, service, command string) []string {
	var serve string
	switch {
	case state["state"] == "active":
		serve = "serve: running"
		if missing := absent(podKeys, names); len(missing) > 0 {
			serve += fmt.Sprintf(" (no tokens: %s missing, landings take the fallback)", strings.Join(missing, ", "))
		}
	case state["bin"] != "yes":
		serve = "serve: not running (cistore is not installed: no pinned release yet)"
	case state["seed"] != "yes":
		serve = fmt.Sprintf("serve: not running (no broker config yet; `%s start` makes it)", command)
	default:
		word := state["state"]
		if word == "" {
			word = "unknown"
		}
		serve = fmt.Sprintf("serve: not running (%s; `journalctl -u %s` on the box)", word, service)
	}
	bucket := "bucket key: present"
	if missing := absent(bucketKeys, names); len(missing) > 0 {
		bucket = fmt.Sprintf("bucket key: missing %s (landings go on without the record)", strings.Join(missing, ", "))
	}
	return []string{serve, bucket}
}

func absent(want []string, have map[string]bool) []string {
	var out []string
	for _, n := range want {
		if !have[n] {
			out = append(out, n)
		}
	}
	return out
}

// jobsLine is `jobs:` and the running jobs by id (and when each started), `none`, or `can't tell` when the service does not answer.
func (d Deps) jobsLine(ctx context.Context, ip string) string {
	res, err := d.SSH.Run(ctx, ip, JobsCommand(d.Box, "list"), nil, callLimit)
	var reply jobs.Reply
	if err != nil || !ReadReply(res.Output, &reply) || !reply.OK {
		return "jobs: can't tell (no answer from the job service)"
	}
	var running []string
	for _, j := range reply.Jobs {
		if j.State == jobs.StateRunning {
			running = append(running, fmt.Sprintf("%s (since %s)", j.ID, j.Started.Format(time.RFC3339Nano)))
		}
	}
	if len(running) == 0 {
		return "jobs: none"
	}
	return "jobs: " + strings.Join(running, ", ")
}

// JobsCommand is what asks the job service on the box (`list` or `stop`), as the daemon's user with the caller's login.
func JobsCommand(b *cibox.Box, verb string) string {
	argv := []string{"runuser", "-u", b.Users.Daemon, "--", b.Program("job-runner"), verb, "--config", b.JobConfig(), "--credentials", b.JobCaller(), "--json", "--timeout", "10"}
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = remote.Quote(a)
	}
	return strings.Join(quoted, " ")
}

// ReadReply reads the service's reply, the last line of the call's output.
func ReadReply(output string, reply *jobs.Reply) bool {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	return json.Unmarshal([]byte(lines[len(lines)-1]), reply) == nil
}

// swapLine is `swap: 2.0 GB, 115 MB used`, `swap: none`, or `can't tell`.
func (d Deps) swapLine(ctx context.Context, ip string) string {
	text, ok := d.ask(ctx, ip, "grep -E '^Swap(Total|Free):' /proc/meminfo", nil)
	var total, free int64
	var haveTotal, haveFree bool
	if ok {
		for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
			name, rest, _ := strings.Cut(line, ":")
			var kb int64
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				return swapUnknown
			}
			if _, err := fmt.Sscan(fields[0], &kb); err != nil {
				return swapUnknown
			}
			switch name {
			case "SwapTotal":
				total, haveTotal = kb, true
			case "SwapFree":
				free, haveFree = kb, true
			}
		}
	}
	if !haveTotal || !haveFree {
		return swapUnknown
	}
	if total == 0 {
		return "swap: none"
	}
	return fmt.Sprintf("swap: %.1f GB, %d MB used", float64(total)/1048576, (total-free)/1024)
}

const swapUnknown = "swap: can't tell (no answer from the box)"
