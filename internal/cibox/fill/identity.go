package fill

import (
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// Identity is who is asking: FOMO_IDENTITY from the environment, else from the current folder's .env, else from the .env
// at the root of the checkout that holds that folder, else from the repository's; from says which. None is the owner.
func (d Deps) Identity() (name, from string, err error) {
	if v := machinedir.Lookup(d.Where.GOOS, d.Where.Environ)(secretfile.IdentityKey); v != "" {
		return v, "the environment", secretfile.CheckIdentity(v)
	}
	var dirs []string
	if d.Dir != "" {
		dirs = append(dirs, d.Dir, checkoutRoot(d.Dir))
	}
	for _, dir := range append(dirs, d.Box.Root) {
		if dir == "" {
			continue
		}
		file := filepath.Join(dir, ".env")
		values, err := secretfile.Load([]string{file})
		if err != nil {
			return "", "", err
		}
		for k, v := range values {
			if machinedir.Fold(d.Where.GOOS, k) == secretfile.IdentityKey && v != "" {
				return v, file, secretfile.CheckIdentity(v)
			}
		}
	}
	return "", "", nil
}

// checkoutRoot is the nearest folder from dir upwards that holds a git checkout (a worktree's .git is a file), "" for
// none: a command run below an agent's checkout is still that agent's.
func checkoutRoot(dir string) string {
	at, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(at); err == nil {
		at = real
	}
	for {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return at
		}
		if at == filepath.Dir(at) {
			return ""
		}
		at = filepath.Dir(at)
	}
}

// SayIdentity tells whom a command that writes acts as.
func (d Deps) SayIdentity() error {
	name, from, err := d.Identity()
	switch {
	case err != nil:
		return err
	case name == "":
		d.say("acting as the owner: no FOMO_IDENTITY here")
	default:
		d.say("acting as %s (FOMO_IDENTITY from %s)", name, from)
	}
	return nil
}
