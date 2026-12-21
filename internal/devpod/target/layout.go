package target

import (
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Where the pinned tools are under the target's folder: tools/bin (the programs taken from archives, and the Factory's own),
// tools/npm (npm's prefix: the harnesses) and the runtime's folder the pin names (tools/node24).
const (
	toolsName = "tools"
	npmName   = "npm"
	binName   = "bin"
	// incomingName is where an upload waits until its checksum has been checked and it is put in place.
	incomingName = ".incoming"
)

// layout says where each pinned tool is on one target, in the target's own form.
type layout struct {
	r     Remote
	tools []pins.Tool
}

func (l layout) win() bool { return l.r.Target.Windows() }

func (l layout) dir(parts ...string) string {
	return l.r.Join(append([]string{toolsName}, parts...)...)
}

// exe is a program's file name: Windows adds .exe.
func (l layout) exe(name string) string {
	if l.win() {
		return name + ".exe"
	}
	return name
}

// nodeDir is the runtime's folder, the one the pin file names.
func (l layout) nodeDir() string {
	for _, t := range l.tools {
		if t.Into != "" {
			return l.dir(t.Into)
		}
	}
	return l.dir("node")
}

// program is the file a pinned tool is run from.
func (l layout) program(t pins.Tool) string {
	switch {
	case t.Into != "" && l.win():
		return l.nodeDir() + `\node.exe`
	case t.Into != "":
		return l.nodeDir() + "/bin/node"
	case t.Npm != "" && l.win():
		return l.dir(npmName, t.Name+".cmd")
	case t.Npm != "":
		return l.dir(npmName, binName, t.Name)
	}
	return l.dir(binName, l.exe(t.Program))
}

// bin is a program of the Factory's, or any file kept beside the pinned programs.
func (l layout) bin(file string) string { return l.dir(binName, file) }

// PinnedFolders are the folders the launchers put first on the path, the first listed first. The account's machine file need
// not name them.
func PinnedFolders(r Remote, tools []pins.Tool) []string {
	l := layout{r, tools}
	if l.win() {
		return []string{l.dir(binName), l.dir(npmName), l.nodeDir()}
	}
	return []string{l.dir(binName), l.dir(npmName, binName), l.nodeDir() + "/bin"}
}

// incoming is the file name an upload of the named download waits under, with the extension its unpacking needs (Expand-Archive
// takes .zip only).
func (l layout) incoming(name, url string) string {
	ext := ""
	switch {
	case strings.HasSuffix(url, ".tar.gz"):
		ext = ".tar.gz"
	case strings.HasSuffix(url, ".zip"):
		ext = ".zip"
	}
	return l.dir(incomingName, name+ext)
}

// quote is s as one word of the target's own shell.
func (l layout) quote(s string) string {
	if l.win() {
		return psQuote(s)
	}
	return podssh.Quote(s)
}

func (l layout) quoteAll(items []string) string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = l.quote(s)
	}
	return strings.Join(out, ", ")
}

// pathWith is the script line that puts folders first on the path of the commands after it.
func (l layout) pathWith(folders ...string) string {
	if l.win() {
		return fmt.Sprintf("$env:PATH = (@(%s) + @($env:PATH)) -join ';'", l.quoteAll(folders))
	}
	return "PATH=" + podssh.Quote(strings.Join(folders, ":")) + ":$PATH; export PATH"
}
