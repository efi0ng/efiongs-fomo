package opsrepo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/opsrepo"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
	"github.com/efi0ng/efiongs-fomo/internal/sops/sopstest"
)

// Claim: what the pinned sops encrypts passes; a partly encrypted file, a name sops leaves readable, a readable comment,
// a readable whole file and a readable file staged for a commit are each refused, without their text.
func TestOnlyWhollyEncryptedFilesPassTheCheck(t *testing.T) {
	folder := t.TempDir()
	program := filepath.Join(folder, "sops")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if err := os.WriteFile(program, sopstest.Program(t), 0o755); err != nil {
		t.Fatal(err)
	}
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(folder, "age.key")
	if err := os.WriteFile(keyFile, []byte(key.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := sops.Program{Path: program, KeyFile: keyFile, Environ: os.Environ()}
	seal := func(text string, f sops.Form, name string) string {
		t.Helper()
		out, err := p.Encrypt([]byte(text), f, []string{key.Recipient().String()}, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	env := seal("# sekrit note\nTOKEN=sekrit-1\nEMPTY=\n", sops.Env, "shared.env")
	whole := seal("sekrit-key\n", sops.Whole, "a.pem")

	root := t.TempDir()
	put := func(file, text string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := func() string {
		t.Helper()
		all, _, err := opsrepo.Check(root)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(all, "\n"), "sekrit") {
			t.Error("the check shows a value")
		}
		return strings.Join(all, "\n")
	}
	const identities, keys = "secrets/identities/shared.env", "secrets/keys/a.pem"
	put(identities, env)
	put(keys, whole)
	if got := found(); got != "" {
		t.Fatal("encrypted files are refused:", got)
	}
	for why, bad := range map[string]struct{ file, text string }{
		"a readable line":            {identities, env + "ADDED=sekrit-2\n"},
		"a readable comment":         {identities, "# sekrit\n" + env},
		"an _unencrypted name":       {identities, seal("TOKEN=a\nNOTE_unencrypted=sekrit-3\n", sops.Env, "shared.env")},
		"a value after the cipher":   {identities, strings.Replace(env, "type:str]\n", "type:str]sekrit\n", 1)},
		"a made-up sops line":        {identities, env + "sops_note=sekrit-4\n"},
		"a readable env file":        {identities, "TOKEN=sekrit-5\n"},
		"a readable key":             {keys, "sekrit-6\n"},
		"readable data in the shape": {keys, strings.Replace(whole, `"data": "`, `"data": "sekrit`, 1)},
		"a second data key":          {keys, strings.Replace(whole, `"data":`, `"data": "sekrit", "data":`, 1)},
		"a second key by case":       {keys, strings.Replace(whole, `"data":`, `"Data": "sekrit", "data":`, 1)},
		"text after the document":    {keys, whole + "} sekrit"},
		"a further readable field":   {keys, strings.Replace(whole, `"data":`, `"note": "sekrit", "data":`, 1)},
		"a readable other file":      {"secrets/private-words.txt", "sekrit-7\n"},
		"an env file among the keys": {"secrets/keys/b.env", env},
	} {
		put(bad.file, bad.text)
		if got := found(); !strings.Contains(got, bad.file+": ") {
			t.Errorf("%s passed: %q", why, got)
		}
		put(identities, env)
		put(keys, whole)
		for _, extra := range []string{"secrets/private-words.txt", "secrets/keys/b.env"} {
			os.Remove(filepath.Join(root, filepath.FromSlash(extra)))
		}
	}

	// A folder that is none of the repository's is no clean one; one with no secrets says it read none.
	empty := t.TempDir()
	if _, _, err := opsrepo.Check(empty); err == nil {
		t.Error("a folder that is no repository passed")
	}
	if err := os.WriteFile(filepath.Join(empty, "rights.toml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if found, checked, err := opsrepo.Check(empty); err != nil || checked != 0 || len(found) != 0 {
		t.Error("a repository with no secrets:", found, checked, err)
	}

	// Staged readable, then put right in the folder: the commit would still take the readable one.
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	git("init", "-q")
	put(identities, "TOKEN=sekrit-8\n")
	git("add", "-A")
	put(identities, env)
	if got := found(); !strings.Contains(got, identities+": ") {
		t.Errorf("a readable file in the index passed: %q", got)
	}
}
