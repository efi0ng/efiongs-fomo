package launcher

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Name is the launcher's file name on goos.
func Name(goos string) string {
	if goos == "windows" {
		return "fomo.exe"
	}
	return "fomo"
}

// Place puts the program at src, whose sha256 is want, at dst: nothing happens when dst already has that sha256. A
// program that is running there is renamed aside first (Windows will not overwrite it, and a rename it allows), and
// the files renamed aside by earlier runs are removed when they can be (not while still running). changed says
// whether dst was written.
func Place(src, dst, want string) (changed bool, err error) {
	if HasSHA256(dst, want) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".fomo-new.")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, cerr := io.Copy(tmp, in)
	if err := tmp.Close(); cerr == nil {
		cerr = err
	}
	if cerr != nil {
		return false, cerr
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return false, err
	}
	if _, err := os.Lstat(dst); err == nil {
		aside := fmt.Sprintf("%s.old-%d", dst, os.Getpid())
		if err := os.Rename(dst, aside); err != nil {
			return false, err
		}
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return false, err
	}
	olds, _ := filepath.Glob(dst + ".old-*")
	for _, o := range olds {
		if strings.HasPrefix(filepath.Base(o), filepath.Base(dst)+".old-") {
			os.Remove(o) // a running one stays until a later run
		}
	}
	return true, nil
}
