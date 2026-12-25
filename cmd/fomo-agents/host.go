package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg"
)

// hostMode is what a command needs of the host's range: install reads the Factory's range fresh and checks the host is
// not held below it; run keeps the range install last read and looks nothing up, unless it has to place a tree.
type hostMode int

const (
	modeInstall hostMode = iota
	modeRunKeep
	modeRunPlace
)

// hostRefusal is a host's version or range that no release meets: install fails and keeps nothing in its place.
type hostRefusal struct{ error }

func (h hostRefusal) Unwrap() error { return h.error }

// hostState is what install needs to say about a host after placing.
type hostState struct {
	path, source, rng string
	own               bool
	factoryHighest    string // the highest release in the Factory's range, for a host with its own package
	factoryRange      string
}

// applyHost puts a Factory host's range in place of the project's [agents] package; it is the same resolver, with another
// text. Without a host file cfg is returned as it was and the state is nil.
func applyHost(o options, e env, cfg agentconf.Config, mode hostMode) (agentconf.Config, *hostState, error) {
	h, path, found, err := agentconf.ReadHost(e.hostFiles)
	if err != nil {
		return cfg, nil, fmt.Errorf("host file: %w", err)
	}
	if !found {
		return cfg, nil, nil
	}
	st := &hostState{path: path}
	if h.Package != "" {
		st.own, st.rng = true, h.Package
		st.source = "the host file " + path
		if mode == modeInstall {
			if err := st.readFactory(o); err != nil {
				return cfg, nil, err
			}
		}
	} else {
		st.source = "the Factory's range on main of " + o.repo
		switch mode {
		case modeRunKeep:
			st.rng = cachedRange(o)
		default:
			if st.rng, err = agentpkg.FactoryRange(o.repo); err != nil {
				return cfg, nil, err
			}
			saveRange(o, st.rng)
		}
	}
	cfg.Package, cfg.Origin = st.rng, st.source
	return cfg, st, nil
}

// readFactory finds the highest release in the Factory's range, so a host held below it can be told.
func (st *hostState) readFactory(o options) error {
	tag, r, err := agentpkg.FactoryHighest(o.repo)
	if err != nil {
		return err
	}
	st.factoryRange, st.factoryHighest = r, tag
	return nil
}

func (st *hostState) line(cfg agentconf.Config) string {
	return fmt.Sprintf("range: %s, from %s (a Factory host; the project's [agents] package is not used)", cfg.Package, st.source)
}

// heldNote is the one note of a host whose own package holds it below the Factory's range.
func (st *hostState) heldNote(placed string) []string {
	if !st.own || st.factoryHighest == "" {
		return nil
	}
	if atLeast, _ := agentconf.ParseRequirement(">=" + st.factoryHighest); atLeast.Matches(placed) {
		return nil
	}
	return []string{agentpkg.HeldWords(placed, st.path, st.factoryRange, st.factoryHighest)}
}

// The range install last read from the Factory is kept in the cache folder, so `run` needs no lookup to tell whether a
// placed tree is still inside it.
func rangeCache(o options) string {
	if o.cache == "" {
		return ""
	}
	return filepath.Join(o.cache, "factory-range")
}

func saveRange(o options, r string) {
	if p := rangeCache(o); p != "" {
		os.MkdirAll(o.cache, 0o755)
		os.WriteFile(p, []byte(r+"\n"), 0o644) // a cache: a failed write only costs the next run a lookup
	}
}

// cachedRange is "" (any release) when install has not read the range on this machine yet.
func cachedRange(o options) string {
	p := rangeCache(o)
	if p == "" {
		return ""
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	r := strings.TrimSpace(string(data))
	if _, err := agentconf.ParseRequirement(r); err != nil {
		return ""
	}
	return r
}

// hostCommand is `fomo-agents host set|show`: it writes and shows the host file.
func hostCommand(args []string, out, errs io.Writer, e env) int {
	if len(args) == 0 || (args[0] != "set" && args[0] != "show") {
		fmt.Fprintf(errs, "fomo-agents: host needs set or show\n%s\n", usage)
		return exitUsage
	}
	flags := flag.NewFlagSet("host "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var pkg string
	var machine, keep bool
	if args[0] == "set" {
		flags.BoolVar(&keep, "keep", false, "write nothing when a host file (this user's or machine-wide) already holds a choice: a Factory set-up's call, so a host's own choice stands")
		flags.StringVar(&pkg, "package", "", "this host's own version or range (default: the Factory's range)")
		flags.BoolVar(&machine, "machine", false, "write the machine-wide file, for every user (as root or an administrator)")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		fmt.Fprintf(errs, "fomo-agents: wrong arguments\n%s\n", usage)
		return exitUsage
	}
	if args[0] == "show" {
		return hostShow(out, errs, e)
	}
	if _, err := agentconf.ParseRequirement(pkg); err != nil {
		fmt.Fprintf(errs, "fomo-agents: host set: --package %v\n", err)
		return exitUsage
	}
	places := e.hostFiles
	if len(places) == 0 || (machine && len(places) < 2) {
		fmt.Fprintln(errs, "fomo-agents: host set: no place for the host file on this machine")
		return exitFailed
	}
	path := places[0]
	if machine {
		path = places[len(places)-1]
	}
	if keep && !machine {
		// The whole lookup, so a per-user file never shadows a valid machine-wide choice, and a file that does not parse is no
		// reason to write past it.
		h, held, found, err := agentconf.ReadHost(places)
		if err != nil {
			fmt.Fprintf(errs, "fomo-agents: host set: %v\n", err)
			return exitFailed
		}
		if found {
			fmt.Fprintln(out, "host: kept "+describeHost(held, h.Package))
			return exitDone
		}
	}
	if err := agentconf.WriteHost(path, agentconf.Host{Package: pkg}); err != nil {
		fmt.Fprintf(errs, "fomo-agents: host set: %v\n", err)
		return exitFailed
	}
	fmt.Fprintln(out, "host: "+describeHost(path, pkg))
	return exitDone
}

func hostShow(out, errs io.Writer, e env) int {
	h, path, found, err := agentconf.ReadHost(e.hostFiles)
	if err != nil {
		fmt.Fprintf(errs, "fomo-agents: host show: %v\n", err)
		return exitFailed
	}
	if !found {
		fmt.Fprintln(out, "host: no host file; this is not a Factory host")
		return exitDone
	}
	fmt.Fprintln(out, "host: "+describeHost(path, h.Package))
	return exitDone
}

func describeHost(path, pkg string) string {
	if pkg == "" {
		return path + ": takes the Factory's range"
	}
	return fmt.Sprintf("%s: package %q", path, pkg)
}
