package fill

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// Target is the file of the repository a `computer set` names, and for a dotenv file the name in it.
type Target struct {
	File, Name string
}

// IsEnv says whether the file holds named values.
func (t Target) IsEnv() bool {
	dir := path.Dir(t.File)
	return (dir == opsrepo.Settings || dir == opsrepo.Identities) && strings.HasSuffix(t.File, ".env")
}

// check refuses what is no file of settings or secrets.
func (t Target) check(r opsrepo.Rights) error {
	name := path.Base(t.File)
	switch {
	case t.IsEnv() && slices.Contains(r.Names(), strings.TrimSuffix(name, ".env")) && assignment.MatchString(t.Name+"=") && !strings.ContainsAny(t.Name, "= ") && !strings.HasSuffix(t.Name, "_unencrypted"):
		return nil
	case t.File == opsrepo.Words && t.Name == "":
		return nil
	case path.Dir(t.File) == opsrepo.Keys && t.Name == "" && !strings.HasPrefix(name, "."):
		return nil
	}
	return fmt.Errorf("set takes %s/ID.env NAME, %s/ID.env NAME, %s/FILE or %s, where ID is %s", opsrepo.Settings, opsrepo.Identities, opsrepo.Keys, opsrepo.Words, strings.Join(r.Names(), " or "))
}

// Set changes one value or one file of the repository. value is asked for only when everything else is in order.
func Set(ctx context.Context, d Deps, t Target, value func() ([]byte, error)) error {
	if err := d.SayIdentity(); err != nil {
		return err
	}
	w, err := change(ctx, d)
	if err != nil {
		return err
	}
	t.File = path.Clean(filepath.ToSlash(t.File))
	if err := t.check(w.rights); err != nil {
		return err
	}
	data, err := value()
	if err != nil {
		return err
	}
	var out []byte
	if t.IsEnv() {
		sealed := path.Dir(t.File) == opsrepo.Identities
		text := strings.TrimRight(string(data), "\r\n")
		if text == "" {
			return errors.New("the value is empty: nothing was written")
		}
		line, err := render(t.Name, text)
		if err != nil {
			return err
		}
		held, err := w.held(t.File, sealed)
		if err != nil {
			return err
		}
		if held.values[machinedir.Fold(d.Where.GOOS, t.Name)] != text {
			if out, err = w.env(t.File, sealed, []pair{{t.Name, line}}); err != nil {
				return err
			}
		}
	} else if out, _, err = w.whole(t.File, data); err != nil {
		return err
	}
	what := strings.TrimSpace(t.File + " " + t.Name)
	if out == nil {
		d.say("%s holds that already: unchanged", what)
		return nil
	}
	if err := privatefile.Write(w.repo(t.File), out); err != nil {
		return err
	}
	d.say("%s changed; commit it and push", what)
	return nil
}
