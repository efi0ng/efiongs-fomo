// Package pagecount counts the pages a list of items needs.
package pagecount

// Pages returns how many pages of perPage items are needed to show total
// items; a last page that is only partly filled still counts as a page.
func Pages(total, perPage int) int {
	if perPage <= 0 || total <= 0 {
		return 0
	}
	return total / perPage
}
