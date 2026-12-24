package commands

import (
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// Controls runs a button's command. Everything outside the process is a field, so a test runs none.
type Controls struct {
	Offered func() map[string]words.Action // the buttons offered now, from the latest readings
	Refusal func(id string) string         // why a button is not offered now
	Command func(id string) (Command, error)
	Logs    string // this monitor's logs folder
	Exe     string // the Monitor's own program, which runs the hidden wrapper
	// Spawn starts the wrapped command line apart from the window, its output appended to the log, with env as its environment (nil: this
	// process's own).
	Spawn func(program string, args []string, dir, log string, env []string) error
	Wake  func(source string) // asks a source again at once
	// Reread (optional) reads the command logs again so Offered decides on them, under mu with the decision and the start.
	Reread func()
	Now    func() time.Time
	mu     sync.Mutex
}

// Run starts the command of a button offered now, detached, its output in a new log, and asks the activity source again at once.
// It returns "" or why it did not run, in words for the window.
func (c *Controls) Run(id string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Reread != nil {
		c.Reread()
	}
	action, offered := c.Offered()[id]
	if !offered {
		return c.Refusal(id)
	}
	return c.start(action.ID, action.Title())
}

// Automatic starts the command of an id no button offers (the unattended update), logged like a button's. It reads the command logs again first and
// starts only if allowed still says so, so it never starts beside another command.
func (c *Controls) Automatic(id, title string, allowed func() bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Reread != nil {
		c.Reread()
	}
	if !allowed() {
		return "not allowed now"
	}
	return c.start(id, title)
}

// start runs the command of id in a new log; the caller holds mu.
func (c *Controls) start(id, title string) string {
	command, err := c.Command(id)
	if err != nil {
		return "That isn't available now"
	}
	log, err := NewLog(c.Logs, id, title, c.Now())
	if err != nil {
		return "Couldn't start that. Try again."
	}
	program, args := command.Wrapped(c.Exe)
	if err := c.Spawn(program, args, command.Dir, log, command.Environ()); err != nil {
		return "Couldn't start that. Try again."
	}
	c.Wake("activity")
	if c.Reread != nil { // the command shows as running at once, not after the next reading
		c.Reread()
	}
	return ""
}
