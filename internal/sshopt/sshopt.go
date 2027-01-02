// Package sshopt writes options for the system's ssh program.
package sshopt

import "strings"

// KnownHosts is the value after ssh's `-o` that names the known-hosts file at path. ssh splits this option's value at spaces
// (it may name several files), so a path ssh would not read as one plain word is in double quotes inside the value. Any other
// path is bare: a line with no inner quotes can be pasted into every shell, PowerShell included. A caller that makes a shell
// line of it quotes the whole word for that shell as well.
func KnownHosts(path string) string {
	if strings.ContainsAny(path, " \t\"'\\#") {
		path = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
	}
	return "UserKnownHostsFile=" + path
}
