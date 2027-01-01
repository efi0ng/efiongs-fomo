package fill

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

// writing is a session that changes the repository: the identity may, the checkout is current, and this computer is one
// of those the files are encrypted for, so that it can read back what it writes.
type writing struct {
	*session
	recipients []string
}

func change(ctx context.Context, d Deps) (*writing, error) {
	s, err := open(d, opsrepo.Set)
	if err != nil {
		return nil, err
	}
	if !s.found {
		return nil, fmt.Errorf("%s has no %s: write it first (the recovery key's public half, and each identity's rights)", s.root, opsrepo.RightsFile)
	}
	if err := s.current(ctx); err != nil {
		return nil, err
	}
	list, err := d.computersList()
	if err != nil {
		return nil, err
	}
	public, err := d.AgeKey()
	if err != nil {
		return nil, err
	}
	if !listed(list, public) {
		return nil, errors.New("this computer's age key is not in the list: run set-up, then add it; nothing was written")
	}
	return &writing{session: s, recipients: s.recipients(list)}, nil
}

// pair is a name and its line.
type pair struct{ name, line string }

// env is the repository's dotenv file with the pairs set in it. An encrypted file that is there keeps its other lines.
func (w *writing) env(file string, sealed bool, pairs []pair) ([]byte, error) {
	old, err := os.ReadFile(w.repo(file))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if !sealed {
		text := string(old)
		for _, p := range pairs {
			text = withLine(w.Where.GOOS, text, p.name, p.line)
		}
		return []byte(text), nil
	}
	program, err := w.sops()
	if err != nil {
		return nil, err
	}
	if old == nil {
		var text strings.Builder
		for _, p := range pairs {
			text.WriteString(p.line + "\n")
		}
		return program.Encrypt([]byte(text.String()), sops.Env, w.recipients, file)
	}
	for _, p := range pairs {
		_, value, _ := strings.Cut(p.line, "=")
		if old, err = program.Set(w.repo(file), old, p.name, value); err != nil {
			return nil, err
		}
	}
	return old, nil
}

// held is the repository's dotenv file as its readers would see it, empty when it is not there.
func (w *writing) held(file string, sealed bool) (dotenv, error) {
	var text []byte
	var err error
	if _, err = os.Stat(w.repo(file)); errors.Is(err, fs.ErrNotExist) {
		return parseDotenv(w.Where.GOOS, "", file)
	}
	if sealed {
		text, err = w.decrypt(file)
	} else {
		text, err = os.ReadFile(w.repo(file))
	}
	if err != nil {
		return dotenv{}, err
	}
	return parseDotenv(w.Where.GOOS, string(text), file)
}

// whole is the encrypted file for data, nil when the repository holds it already. differs says it holds something else.
func (w *writing) whole(file string, data []byte) (sealed []byte, differs bool, err error) {
	if _, err := os.Stat(w.repo(file)); err == nil {
		old, err := w.decrypt(file)
		if err != nil {
			return nil, false, err
		}
		if cibox.LF(string(old)) == cibox.LF(string(data)) {
			return nil, false, nil
		}
		differs = true
	}
	program, err := w.sops()
	if err != nil {
		return nil, false, err
	}
	sealed, err = program.Encrypt(data, sops.Whole, w.recipients, file)
	return sealed, differs, err
}
