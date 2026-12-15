package pagecount

import "testing"

func TestPagesExactMultiple(t *testing.T) {
	if got := Pages(20, 10); got != 2 {
		t.Fatalf("Pages(20, 10) = %d, want 2", got)
	}
}

func TestPagesEmpty(t *testing.T) {
	if got := Pages(0, 10); got != 0 {
		t.Fatalf("Pages(0, 10) = %d, want 0", got)
	}
}
