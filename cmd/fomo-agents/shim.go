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

// parseShim reads the last line of an npm shim that passes its arguments on (%*): `"%dp0%\prog.exe"  %*` or, for a
// script, `"%_prog%"  "%dp0%\script.js"  %*`, where _prog is node.exe beside the shim when it is there and node
// otherwise. ok is false when the text is no such shim or the program it names is not there.
func parseShim(text, dir string, lookPath func(string) (string, error)) (program string, before []string, ok bool) {
	var line string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "%*") {
			line = l
		}
	}
	var tokens []string
	for _, m := range quotedRe.FindAllStringSubmatch(line, -1) {
		tokens = append(tokens, expandShimPath(m[1], dir))
	}
	if len(tokens) == 0 {
		return "", nil, false
	}
	if strings.EqualFold(tokens[0], "%_prog%") {
		if len(tokens) < 2 {
			return "", nil, false
		}
		node := filepath.Join(dir, "node.exe")
		if !isFile(node) {
			var err error
			if node, err = lookPath("node"); err != nil {
				return "", nil, false
			}
		}
		return node, []string{tokens[1]}, isFile(tokens[1])
	}
	return tokens[0], nil, isFile(tokens[0])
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
