package session

import "strings"

// winQuote is one argument as Windows' command-line parsing reads it back (the rules of syscall.EscapeArg, which exists
// only on Windows builds; CommandLine may be asked for Windows' quoting anywhere).
func winQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			slashes++
			b.WriteByte(c)
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes+1))
			b.WriteByte(c)
			slashes = 0
		default:
			slashes = 0
			b.WriteByte(c)
		}
	}
	b.WriteString(strings.Repeat(`\`, slashes)) // backslashes before the closing quote must be doubled
	b.WriteByte('"')
	return b.String()
}
