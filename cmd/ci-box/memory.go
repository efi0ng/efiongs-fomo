package main

import (
	"flag"
	"fmt"
	"io"
	"path"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
)

// memorySender is how this box's reading reaches the central broker: the box learns its kind from the copy its start
// left, and its broker and login from the pool's folder, a Factory constant on every box that has one.
func memorySender() memory.Sender {
	return memory.Sender{CentralCopy: cibox.BoxCopy, ProductCopy: cibox.ProductCopy, Store: path.Join(cibox.FactoryProductBox().Pool.Dir, "cistore.toml")}
}

// memoryCommand prints the box's memory reading, one JSON line: the box's timer runs it each minute as the daemon's user and the journal keeps the line.
// Then it sends the line to the central broker; a send that fails is said on errs and is no failure of the command.
// The flags are for tests and for comparing with another reading of the same files.
func memoryCommand(args []string, out, errs io.Writer, now func() time.Time, sender memory.Sender) error {
	flags := flag.NewFlagSet("memory", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	where := memory.Default(0)
	flags.StringVar(&where.Proc, "proc", where.Proc, "the folder of the process files")
	flags.StringVar(&where.Passwd, "passwd", where.Passwd, "the user list")
	at := flags.Int64("now", 0, "the time to report, in seconds since 1970 (default: the clock)")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return usageError("memory takes only --proc, --passwd and --now")
	}
	where.Now = *at
	if where.Now == 0 {
		where.Now = now().Unix()
	}
	line := memory.Line(where)
	if _, err := fmt.Fprintln(out, line); err != nil {
		return err
	}
	if err := sender.Send(line); err != nil {
		fmt.Fprintln(errs, "ci-box memory: the reading was not sent:", err)
	}
	return nil
}
