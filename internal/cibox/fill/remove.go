package fill

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// Reseal is every encrypted file of the repository that is not for exactly the computers of list and the recovery key,
// encrypted for them. Nothing is written: the caller writes them with the list. A repository with no secrets needs
// nothing, not even a current checkout.
func Reseal(ctx context.Context, d Deps, list computers.List, action string) ([]privatefile.File, error) {
	sealed, err := d.sealedFiles()
	if err != nil || len(sealed) == 0 {
		return nil, err
	}
	s, err := open(d, action)
	if err != nil {
		return nil, err
	}
	if !s.found {
		return nil, fmt.Errorf("%s holds secrets and no %s: nothing was written", s.root, opsrepo.RightsFile)
	}
	if err := s.current(ctx); err != nil {
		return nil, err
	}
	program, err := s.sops()
	if err != nil {
		return nil, err
	}
	var out []privatefile.File
	for _, file := range sealed {
		text, err := program.Reseal(s.repo(file), opsrepo.Form(file), s.recipients(list))
		if err != nil {
			return nil, fmt.Errorf("%s cannot be opened with this computer's key: nothing was written", file)
		}
		if text != nil {
			out = append(out, privatefile.File{Path: s.repo(file), Data: text})
		}
	}
	return out, nil
}

// Remove takes a computer out of the list and out of every encrypted file's readers, and names every key it may hold a
// copy of.
func Remove(ctx context.Context, d Deps, name string) error {
	d.say("FIRST delete the device of that computer in Tailscale's console: until then it has root on the server and on each product box")
	d.say("it can still sign in to the broker with the shared passwords until the planned rebuild")
	if err := d.SayIdentity(); err != nil {
		return err
	}
	if _, err := open(d, opsrepo.Remove); err != nil {
		return err
	}
	file := filepath.Join(d.Box.Root, computers.FileName)
	list, err := computers.ReadForRewrite(file)
	if err != nil {
		return fmt.Errorf("%w: nothing was written", err)
	}
	left := slices.DeleteFunc(slices.Clone(list), func(c computers.Computer) bool { return c.Name == name })
	if len(left) == len(list) {
		return errors.New("no computer of that name is in the list: nothing was written")
	}
	out, err := Reseal(ctx, d, left, opsrepo.Remove)
	if err != nil {
		return err
	}
	text, err := left.Text()
	if err != nil {
		return err
	}
	if err := privatefile.WriteAll(append(out, privatefile.File{Path: file, Data: []byte(text)})); err != nil {
		return err
	}
	d.say("%s is out of the list and %d encrypted files are no longer for it; commit, push, then `ci-box box push`", name, len(out))
	keys, err := d.secretNames()
	if err != nil {
		return err
	}
	if len(keys) > 0 {
		d.say("replace each of these at its provider, since that computer may hold a copy: %s", strings.Join(keys, ", "))
	}
	return nil
}

// secretNames are the names in the encrypted identity files, which sops leaves readable, and the key files.
func (d Deps) secretNames() ([]string, error) {
	sealed, err := d.sealedFiles()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, file := range sealed {
		if path.Dir(file) == opsrepo.Keys {
			names = append(names, "keys/"+path.Base(file))
		}
		if path.Dir(file) != opsrepo.Identities {
			continue
		}
		data, err := os.ReadFile(filepath.Join(d.Box.Root, filepath.FromSlash(file)))
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(data), "\n") {
			if m := assignment.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "sops_") {
				names = append(names, strings.TrimSuffix(path.Base(file), ".env")+" "+m[1])
			}
		}
	}
	return names, nil
}
