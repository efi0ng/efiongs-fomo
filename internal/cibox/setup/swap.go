package setup

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	swapFile  = "/swapfile"
	fstabFile = "/etc/fstab"
)

// inFstab is whether fstab already has a line for the swap file.
func inFstab(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		words := strings.Fields(line)
		if len(words) > 0 && !strings.HasPrefix(words[0], "#") && words[0] == swapFile {
			return true
		}
	}
	return false
}

// swapStep runs one command of the swap set-up.
func swapStep(h Host, argv ...string) error {
	if code, out := h.Run(argv); code != 0 {
		return fmt.Errorf("%s failed (%d): %s", argv[0], code, oneLine(out, 200))
	}
	return nil
}

// ensureSwap makes the box's swap file, the safety net under a landing's memory peak. A /swapfile that is active, of any size (a hand-made one), is
// kept and only gets its fstab line; an inactive one that is not the full size (a failed allocation left it) is made again. A failure is said in one
// line and never fails the set-up: the next run tries again.
func (r *run) ensureSwap() {
	if err := r.swap(); err != nil {
		r.h.Say(fmt.Sprintf("provision: swap was not set up (%v); the next run tries again", err))
	}
}

func (r *run) swap() error {
	size := strconv.Itoa(r.box.Droplet.SwapGB) + "G"
	_, active := r.h.Run([]string{"swapon", "--show=NAME", "--noheadings"})
	if !strings.Contains(" "+strings.Join(strings.Fields(active), " ")+" ", " "+swapFile+" ") {
		if code, out := r.h.Run([]string{"stat", "-c", "%s", swapFile}); code != 0 || strings.TrimSpace(out) != strconv.Itoa(r.box.Droplet.SwapGB<<30) {
			// A failed allocation can leave an empty file: made again, not formatted. Private from the first byte.
			for _, argv := range [][]string{{"install", "-m", "0600", "/dev/null", swapFile}, {"fallocate", "-l", size, swapFile}} {
				if err := swapStep(r.h, argv...); err != nil {
					return err
				}
			}
		}
		for _, argv := range [][]string{{"chmod", "0600", swapFile}, {"mkswap", swapFile}, {"swapon", swapFile}} {
			if err := swapStep(r.h, argv...); err != nil {
				return err
			}
		}
	}
	old, _, err := read(r.h, fstabFile)
	if err != nil || inFstab(string(old)) {
		return err
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return r.h.Write(fstabFile, []byte(text+swapFile+" none swap sw 0 0\n"), Spec{Mode: 0o644})
}
