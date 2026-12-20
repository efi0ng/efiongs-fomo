package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
)

// memoryCommand prints the box's memory reading, one JSON line: the box's timer runs it each minute as the daemon's user and the journal keeps the line.
// The flags are for tests and for comparing with another reading of the same files.
func memoryCommand(args []string, out io.Writer, now func() time.Time) error {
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
	_, err := fmt.Fprintln(out, memory.Line(where))
	return err
}
