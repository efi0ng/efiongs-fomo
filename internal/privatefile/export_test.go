package privatefile

import (
	"errors"
	"os"
)

// FailRename makes WriteAll's replacing of path fail until the returned call.
func FailRename(path string) (restore func()) {
	rename = func(from, to string) error {
		if to == path {
			return errors.New("refused by the test")
		}
		return os.Rename(from, to)
	}
	return func() { rename = os.Rename }
}
