package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	quotedRe = regexp.MustCompile(`"([^"]*)"`)
	dp0Re    = regexp.MustCompile(`(?i)%dp0%|%~dp0`)
)

// resolveProgram turns the file a PATH search found into the program to start. On Windows an npm shim (a .cmd file)
// is read and the program it names is started instead: the shim would cut a multi-line argument at its first line
// without an error. The result is the program and the arguments that go before the caller's own (node.exe's script).
// A .cmd that is not an npm shim, a .bat and a .ps1 are refused. Elsewhere the file is the program.
func resolveProgram(found string, windows bool, lookPath func(string) (string, error)) (program string, before []string, err error) {
	if !windows {
		return found, nil, nil
	}
	switch strings.ToLower(filepath.Ext(found)) {
	case ".cmd":
		text, rerr := os.ReadFile(found)
		if rerr == nil {
			if program, before, ok := parseShim(string(text), filepath.Dir(found), lookPath); ok {
				return program, before, nil
			}
		}
	case ".bat", ".ps1":
	default:
		return found, nil, nil
	}
	return "", nil, fmt.Errorf("%s is not a program fomo-agents can start (it reads an npm shim, nothing else that is a script); give the program itself with --exe, and --exe-arg for its first arguments", found)
}

// shimTailRe is the end of a shim's last line before %*: an optional bare `node`, then one or more quoted words.
var shimTailRe = regexp.MustCompile(`(?i)(?:^|[\s&(])(node(?:\.exe)?\s+)?((?:"[^"]*"\s*)+)$`)

// parseShim reads the last line of an npm shim that passes its arguments on (%*). Three forms are known:
// `"%dp0%\prog.exe"  %*` (npm 7 and later, a native program), `"%_prog%"  "%dp0%\script.js"  %*` (the same, a script;
// _prog is node.exe beside the shim when it is there and node otherwise) and `node  "%~dp0\script.js"  %*` (npm 6 and
// pnpm). Anything else, such as a script as the program, is no shim: ok is false, and so it is when the program or the
// script it names is not there.
func parseShim(text, dir string, lookPath func(string) (string, error)) (program string, before []string, ok bool) {
	var line string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "%*") {
			line = l
		}
	}
	head, _, _ := strings.Cut(line, "%*")
	m := shimTailRe.FindStringSubmatch(strings.TrimSpace(head))
	if m == nil {
		return "", nil, false
	}
	var tokens []string
	for _, q := range quotedRe.FindAllStringSubmatch(m[2], -1) {
		tokens = append(tokens, expandShimPath(q[1], dir))
	}
	node := func() (string, bool) {
		if p := filepath.Join(dir, "node.exe"); isFile(p) {
			return p, true
		}
		p, err := lookPath("node")
		return p, err == nil
	}
	switch {
	case m[1] != "": // node "script"
		program, found := node()
		return program, tokens, found && allFiles(tokens)
	case strings.EqualFold(tokens[0], "%_prog%"):
		program, found := node()
		return program, tokens[1:], found && len(tokens) > 1 && allFiles(tokens[1:])
	case strings.HasSuffix(strings.ToLower(tokens[0]), ".exe"):
		return tokens[0], tokens[1:], isFile(tokens[0]) && allFiles(tokens[1:])
	}
	return "", nil, false
}

func allFiles(paths []string) bool {
	for _, p := range paths {
		if !isFile(p) {
			return false
		}
	}
	return true
}

// expandShimPath puts the shim's folder in for %dp0% and uses this system's separator.
func expandShimPath(token, dir string) string {
	token = dp0Re.ReplaceAllLiteralString(token, dir)
	return strings.ReplaceAll(token, `\`, string(filepath.Separator))
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
