package sources

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

// noted says whether a central Droplet's daemon holds a landing test: one ssh call reads each product's note, a line
// each, after its number. A note is there while the daemon holds the test, one it waits for the product's box to run
// too. It gives the record (nil when it cannot be read: a note that is there is never idle) and product of the first that
// runs, else of the first that waits (the daemon's `retry_at`): a waiting one never hides another box's running test.
func (b Box) noted(ip string) (running bool, record landingstage.Record, product project.Product, known bool) {
	var reads []string
	for i, q := range b.Facts.Products {
		reads = append(reads, fmt.Sprintf("printf '%d '; cat %s 2>/dev/null; echo", i, remote.Quote(q.Note)))
	}
	code, out := b.ssh(ip, strings.Join(reads, "; "))
	if code != 0 {
		return false, nil, product, false
	}
	var waits landingstage.Record
	var waiting project.Product
	for _, line := range strings.Split(out, "\n") {
		number, note, _ := strings.Cut(line, " ")
		i, err := strconv.Atoi(number)
		if err != nil || i < 0 || i >= len(b.Facts.Products) || strings.TrimSpace(note) == "" {
			continue
		}
		record, _ = landingstage.Decode([]byte(note))
		if record["retry_at"] == nil {
			return true, record, b.Facts.Products[i], true
		}
		if waits == nil {
			waits, waiting = record, b.Facts.Products[i]
		}
	}
	return waits != nil, waits, waiting, true
}
