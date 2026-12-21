package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/passreading"
	"github.com/efi0ng/efiongs-fomo/internal/prices"
	"github.com/efi0ng/efiongs-fomo/internal/sessionusage"
)

// passEvery is how often --watch reads the database again.
const passEvery = 2 * time.Second

// passCommand prints one JSON line with the whole spend of an OpenCode data folder, subagents' sessions included. With
// --watch it prints again, on a new line each time, whenever the figure has changed, until it is stopped. A folder with
// no readable database prints nothing and fails (watching: waits): a spend not known is never a line of zeros.
func passCommand(args []string, out, errs io.Writer) error {
	flags := flag.NewFlagSet("pass", flag.ContinueOnError)
	flags.SetOutput(errs)
	dir := flags.String("data", "", "the OpenCode data folder, the one that holds opencode.db")
	watch := flags.Bool("watch", false, "print again whenever the figure has changed, until stopped")
	pricesFile := flags.String("prices", "", "a price list file that replaces the built-in one")
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	if *dir == "" {
		return usageError("--data is required")
	}
	list, err := prices.Load(*pricesFile)
	if err != nil {
		fmt.Fprintf(errs, "model-use: the price list is unreadable, every model is unpriced: %v\n", err)
	}
	if !*watch {
		r, err := readPass(*dir, list)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, r.Line())
		return err
	}
	last := ""
	for {
		// a database not made yet, or caught mid-write, is read again at the next turn
		if r, err := readPass(*dir, list); err == nil && r.Line() != last {
			last = r.Line()
			// a new line first: the harness may be midway through a line of its own on the same output
			if _, err := fmt.Fprintf(out, "\n%s\n", last); err != nil {
				return err
			}
		}
		time.Sleep(passEvery)
	}
}

func readPass(dir string, list prices.List) (passreading.Reading, error) {
	if info, err := os.Stat(sessionusage.OpenCodeDB(dir)); err != nil || info.IsDir() {
		return passreading.Reading{}, fmt.Errorf("no OpenCode database in %s", dir)
	}
	o, err := sessionusage.OpenOpenCode(dir)
	if err != nil {
		return passreading.Reading{}, err
	}
	defer o.Close()
	usages, readable, err := o.Usages()
	if err != nil {
		return passreading.Reading{}, err
	}
	if !readable {
		return passreading.Reading{}, errors.New("the database cannot be read in full")
	}
	return passreading.Of(usages, list), nil
}
