package pmcheck

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// What fills the PM's context is the files' total size, so the limit is in bytes and line length does not count.
const (
	pageLimit  = 3000
	notesLimit = 2000
)

// pageSizes warns of page.md and notes.md, beside pm.toml, when one is over its limit. A file at its limit, or
// missing, says nothing.
func (c *checker) pageSizes(context.Context) []Part {
	var lines []string
	for _, f := range []struct {
		name  string
		limit int64
	}{{"page.md", pageLimit}, {"notes.md", notesLimit}} {
		info, err := os.Stat(filepath.Join(c.set.Dir, f.name))
		if err == nil && info.Size() > f.limit {
			lines = append(lines, fmt.Sprintf("%s is %d bytes, over %d: prune it now", f.name, info.Size(), f.limit))
		}
	}
	return []Part{{Lines: lines}}
}
