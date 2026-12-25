package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
)

// checkLimit is how long a downloaded Monitor has to read this PC's settings file.
const checkLimit = 30 * time.Second

// SettingsCheck asks a downloaded Monitor whether it accepts this PC's monitor.toml, before it replaces the running one. Only a pass (exit 0)
// is a go: it not starting, not knowing the command, a non-zero exit and no answer in time are all a refusal with its reason.
type SettingsCheck struct {
	File  string // the settings file the running Monitor uses
	Limit time.Duration
}

// Run runs program's check of the settings file.
func (c SettingsCheck) Run(program string) error {
	limit := c.Limit
	if limit == 0 {
		limit = checkLimit
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	var out bytes.Buffer
	cmd := command.Context(ctx, program, commands.CheckSettingsArgs(c.File)...)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 2 * time.Second // a child the program leaves holding the output must not keep the wait past the limit
	err := cmd.Run()
	switch {
	case err == nil || (errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.ExitCode() == 0): // exited 0, a child it left still holds the output
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("the new Monitor did not answer the settings check within %d seconds", int(limit.Seconds()))
	}
	// The new Monitor's own words on the file: it names a key or a project, never a value that could be a secret.
	if said := strings.TrimSpace(out.String()); said != "" {
		if len(said) > 400 {
			said = said[:400] + "..."
		}
		return fmt.Errorf("the new Monitor refuses this PC's monitor.toml: %s", said)
	}
	return fmt.Errorf("the new Monitor could not check this PC's monitor.toml: %v", err)
}
