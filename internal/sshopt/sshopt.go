// Package sshopt writes options for the system's ssh program.
package sshopt

import "strings"

const knownHosts = "UserKnownHostsFile="

// KnownHosts is the value after ssh's `-o` that names the known-hosts file at path. ssh splits this option's value at spaces
// (it may name several files), so a path ssh would not read as one plain word is in double quotes inside the value. Any other
// path is bare. A caller that makes a shell line of it quotes the whole word for that shell as well.
func KnownHosts(path string) string {
	if strings.ContainsAny(path, " \t\"'\\") {
		path = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
	}
	return knownHosts + path
}

// ForWindowsPaste is arg as a person pastes it on Windows: in a KnownHosts value the double quotes become single ones, which
// ssh reads too (from OpenSSH 8.7) and cmd and PowerShell both leave alone. An escaped double quote (`\"`) works in cmd
// only. Any other argument, and a path that itself holds a quote or a backslash, is unchanged.
func ForWindowsPaste(arg string) string {
	path, ok := strings.CutPrefix(arg, knownHosts+`"`)
	if !ok || strings.ContainsAny(strings.TrimSuffix(path, `"`), `"'\`) {
		return arg
	}
	return knownHosts + "'" + strings.TrimSuffix(path, `"`) + "'"
}
