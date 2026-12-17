package main

import (
	"bytes"
	"flag"
	"io"
	"reflect"
	"strings"
	"testing"
)

// The positional name of `drop` may come before, between or after its flags, and every order reads the same.
func TestDropReadsFlagsBeforeAndAfterTheName(t *testing.T) {
	type got struct {
		rest          []string
		force, asJSON bool
		config        string
	}
	read := func(args ...string) got {
		o := &dropOptions{}
		rest, err := parse("drop", args, o.define)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return got{rest, o.force, o.asJSON, o.source.Project}
	}
	want := got{[]string{"pod1"}, true, true, "f.toml"}
	for _, args := range [][]string{
		{"--force", "--json", "--config", "f.toml", "pod1"},
		{"pod1", "--force", "--json", "--config", "f.toml"},
		{"--force", "pod1", "--json", "--config", "f.toml"},
	} {
		if g := read(args...); !reflect.DeepEqual(g, want) {
			t.Errorf("%v: got %+v, want %+v", args, g, want)
		}
	}
	if g := read("pod1", "--json"); !g.asJSON || g.force || !reflect.DeepEqual(g.rest, []string{"pod1"}) {
		t.Errorf("drop NAME --json read as %+v", g)
	}
}

// A real usage error is still exit 2: no name, two names, an unknown flag.
func TestDropUsageErrorsStayExit2(t *testing.T) {
	for _, args := range [][]string{
		{"drop"},
		{"drop", "--json"},
		{"drop", "a", "b"},
		{"drop", "a", "--json", "b"},
		{"drop", "a", "--nonsense"},
	} {
		var out, errs bytes.Buffer
		if code := runMain(args, &out, &errs); code != exitUsage {
			t.Errorf("%v: exit %d, want %d (%s)", args, code, exitUsage, errs.String())
		}
	}
}

// Each subcommand's usage line names every flag its own flag set defines, so a new flag cannot be left out of the text.
func TestUsageNamesEveryFlagOfEachSubcommand(t *testing.T) {
	for _, c := range subcommands {
		f := flag.NewFlagSet(c.name, flag.ContinueOnError)
		f.SetOutput(io.Discard)
		c.flags(f)
		f.VisitAll(func(fl *flag.Flag) {
			if !strings.Contains(c.usage, "--"+fl.Name) {
				t.Errorf("%s: usage does not name --%s: %s", c.name, fl.Name, c.usage)
			}
		})
	}
	for _, c := range subcommands {
		if !strings.Contains(usage, c.usage) {
			t.Errorf("the usage text lacks the %s line", c.name)
		}
	}
}
