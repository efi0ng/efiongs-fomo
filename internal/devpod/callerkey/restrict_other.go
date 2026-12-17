//go:build !windows

package callerkey

// restrict has nothing to add: the mode the file was made with (600) is the whole rule.
func restrict(string) error { return nil }
