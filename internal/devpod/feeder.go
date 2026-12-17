package devpod

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

const (
	pushSeconds    = 90
	prepareSeconds = 180
)

// Feeder puts the ChatGPT login on a machine, a pod or a target, through its receiver (pod-login). The token is the
// command's standard input, never its text.
type Feeder struct {
	// Run runs a command line on the machine with the input on its standard input and returns what it printed.
	Run func(ctx context.Context, command string, stdin []byte) (string, error)
	// Receiver is the receiver's command line on the machine.
	Receiver string
	// Prepare is the command line that makes OpenCode's database: the receiver's with prepare-opencode when empty.
	Prepare string
}

// Push puts one login on the machine and returns the receiver's answer.
func (f Feeder) Push(ctx context.Context, harness, token string) (string, error) {
	data, err := json.Marshal(map[string]string{"harness": harness, "access": token})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, pushSeconds*time.Second)
	defer cancel()
	return f.Run(ctx, f.Receiver, append(data, '\n'))
}

// PrepareOpenCode makes OpenCode's database where the session does not, so a later push can fill its row.
func (f Feeder) PrepareOpenCode(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, prepareSeconds*time.Second)
	defer cancel()
	command := f.Prepare
	if command == "" {
		command = f.Receiver + " prepare-opencode"
	}
	_, err := f.Run(ctx, command, nil)
	return err
}

// NoteLines are the lines of a receiver's answer that are neither a success nor the work of the store that matters.
func NoteLines(answer string) []string {
	var out []string
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasSuffix(line, ": written") || strings.HasSuffix(line, ": updated") || strings.HasSuffix(line, ": created") {
			continue
		}
		out = append(out, line)
	}
	return out
}
