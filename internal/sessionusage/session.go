// Package sessionusage reads what Claude Code's and OpenCode's sessions spent, from the files each harness keeps. It
// only reads: reading OpenCode's live database changes no file. What a session is doing (its turn, why it stopped)
// is not here.
package sessionusage

import "github.com/efi0ng/efiongs-fomo/internal/prices"

// Session is one top-level session as a reader found it. Usages are unknown unless Readable: a session that ran and
// cannot be read has no cost, never a cost of 0.
type Session struct {
	ID          string
	Folder      *string
	First, Last *float64
	Usages      []prices.Message
	Readable    bool
	Claimed     []string // a Claude session's counted message ids; nil for OpenCode
}
