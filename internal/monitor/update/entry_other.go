//go:build !windows && !darwin

package update

// SystemEntry has none: Linux has no window.
func SystemEntry() Entry {
	return Entry{Path: func() (string, bool) { return "", false }, Make: func(string, string) error { return nil }}
}
