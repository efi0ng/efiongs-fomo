//go:build !windows

package privatefile

// restrict has nothing to add: the mode 0600 the staged file was given is the whole rule.
func restrict(string) error { return nil }
