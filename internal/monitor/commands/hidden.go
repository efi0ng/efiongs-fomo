package commands

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// IsHidden is whether the first argument names a hidden command of the Monitor's own program.
func IsHidden(name string) bool {
	return name == DetachedCommand || name == StopStartCommand || name == RemoveCommand || name == CheckSettingsCommand
}

// Hidden runs one hidden command (args[0] names it) with its output on out, and returns the exit code. Its arguments are the ones a
// button's command line gives (Command, Wrapped); none is a secret.
func Hidden(args []string, out io.Writer, env settings.Env) int {
	name, args := args[0], args[1:]
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(out)
	switch name {
	case DetachedCommand:
		seconds := flags.Int("timeout", 0, "")
		if flags.Parse(args) != nil || *seconds <= 0 || flags.NArg() == 0 {
			return 2
		}
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
		return Detached{Out: out, Timeout: time.Duration(*seconds) * time.Second, Command: flags.Args(), Stop: stop}.Run()
	case StopStartCommand:
		logs, launch, box := flags.String("logs", "", ""), flags.String("launcher", "", ""), flags.String("box", "", "")
		if flags.Parse(args) != nil || *logs == "" || *launch == "" || *box == "" || flags.NArg() > 0 {
			return 2
		}
		dir, _ := os.Getwd()
		return StopStart{Logs: *logs, Launcher: *launch, Dir: dir, Out: out, Alive: sources.PidAlive, End: func(pid int) bool { return End(pid, sources.PidAlive) },
			Stop: forceStop(*launch, dir, *box)}.Run()
	case RemoveCommand:
		file := flags.String("settings", "", "")
		if flags.Parse(args) != nil || *file == "" || flags.NArg() != 2 {
			return 2
		}
		return Remove(out, *file, env, flags.Arg(0), flags.Arg(1))
	case CheckSettingsCommand:
		file := flags.String("settings", "", "")
		if flags.Parse(args) != nil || *file == "" || flags.NArg() > 0 {
			return 2
		}
		if _, err := settings.Load(*file, env); err != nil {
			fmt.Fprintln(out, err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(out, "unknown command")
	return 2
}
