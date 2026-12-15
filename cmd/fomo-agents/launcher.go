package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// launcherEnv is what placing the launcher needs from the machine, so a test can give its own.
type launcherEnv struct {
	src          launcher.Source
	cache        string // where released binaries are kept (AFT_CACHE, else the per-user cache)
	goos, goarch string
}

func systemLauncher() launcherEnv {
	cache, _ := launcher.CacheRoot(os.Getenv, runtime.GOOS, os.UserHomeDir)
	return launcherEnv{src: launcher.Default(), cache: cache, goos: runtime.GOOS, goarch: runtime.GOARCH}
}

// placeLauncher puts the pinned suite's `fomo` for this machine at root/.fomo-bin/fomo (fomo.exe on Windows), beside
// .fomo and never inside it, so the swap of .fomo never meets a running program. Its sha256 is the pin's. One that is
// running is renamed aside (launcher.Place). A package whose pin has no fomo yet leaves the launcher alone, with a note.
func placeLauncher(root string, out io.Writer, e env) error {
	l := e.launcher
	pin, err := launcher.LoadPin(filepath.Join(root, filepath.FromSlash(launcher.PinFile)))
	if err != nil {
		fmt.Fprintf(out, "note: %s not placed: %v\n", launcher.BinDir, err)
		return nil
	}
	key, ok := launcher.PlatformKey(l.goos, l.goarch)
	if _, has := pin.Tools["fomo"]; !has || !ok {
		fmt.Fprintf(out, "note: the pinned suite %s has no fomo for %s %s; %s not placed\n", pin.Suite, l.goos, l.goarch, launcher.BinDir)
		return nil
	}
	file, err := launcher.File(pin, "fomo", key)
	if err != nil {
		return err
	}
	cached, err := l.src.Ensure(pin, "fomo", l.cache, key)
	if err != nil {
		return fmt.Errorf("%s not placed: %w", launcher.BinDir, err)
	}
	dst := filepath.Join(root, launcher.BinDir, launcher.Name(l.goos))
	changed, err := launcher.Place(cached, dst, file.SHA256)
	if err != nil {
		return fmt.Errorf("%s not placed: %w", launcher.BinDir, err)
	}
	state := "placed"
	if !changed {
		state = "unchanged:"
	}
	fmt.Fprintf(out, "%s %s\n", state, dst)
	return nil
}
