package sops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
)

// The forms of a file: a dotenv file is encrypted value by value, any other file whole.
type Form int

const (
	Env Form = iota
	Whole
)

// Program is the installed sops with one computer's age key.
type Program struct {
	Path    string   // the program
	KeyFile string   // this computer's private age key
	Environ []string // KEY=VALUE, as os.Environ; its SOPS_ names and home folders are not passed on
}

// hidden are the names that would give sops another key than this computer's: its own settings, and the folders it
// searches for age and ssh keys.
var hidden = []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"}

func (p Program) run(stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := starter.Context(ctx, p.Path, args...)
	folder := filepath.Dir(p.KeyFile)
	var env []string
	for _, kv := range p.Environ {
		name, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		keep := !strings.HasPrefix(name, "SOPS_")
		for _, h := range hidden {
			keep = keep && name != h
		}
		if keep {
			env = append(env, kv)
		}
	}
	for _, h := range hidden {
		env = append(env, h+"="+folder)
	}
	cmd.Env = append(env, "SOPS_AGE_KEY_FILE="+p.KeyFile)
	cmd.Dir = folder
	cmd.Stdin = bytes.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	// What sops says is not passed on: it may quote what it read.
	if err := cmd.Run(); err != nil {
		return nil, errors.New("sops failed")
	}
	return out.Bytes(), nil
}

func (f Form) read() string {
	if f == Env {
		return "dotenv"
	}
	return "binary"
}

// sealed is the type an encrypted file is written in.
func (f Form) sealed() string {
	if f == Env {
		return "dotenv"
	}
	return "json"
}

// copyOf is a copy of the sealed text beside the key, which holds nothing readable, for sops to work on; done removes
// it. Its lines end with a line feed whatever the checkout made of them (git on Windows), which sops needs.
func (p Program) copyOf(sealed []byte) (path string, done func(), err error) {
	f, err := os.CreateTemp(filepath.Dir(p.KeyFile), ".sealed.*")
	if err != nil {
		return "", nil, err
	}
	done = func() { os.Remove(f.Name()) }
	_, err = f.Write(bytes.ReplaceAll(sealed, []byte("\r\n"), []byte("\n")))
	if cerr := f.Close(); err != nil || cerr != nil {
		done()
		return "", nil, errors.Join(err, cerr)
	}
	return f.Name(), done, nil
}

// Decrypt is the content of the encrypted file.
func (p Program) Decrypt(file string, f Form) ([]byte, error) {
	sealed, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	copy, done, err := p.copyOf(sealed)
	if err != nil {
		return nil, err
	}
	defer done()
	out, err := p.run(nil, "decrypt", "--input-type", f.read(), "--output-type", f.read(), copy)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be opened with this computer's key", file)
	}
	return out, nil
}

// Encrypt is plain, encrypted for the recipients (public age keys). name is the file it is for.
func (p Program) Encrypt(plain []byte, f Form, recipients []string, name string) ([]byte, error) {
	out, err := p.run(plain, "encrypt", "--age", strings.Join(recipients, ","),
		"--input-type", f.read(), "--output-type", f.sealed(), "--filename-override", filepath.Base(name))
	if err != nil {
		return nil, fmt.Errorf("%s could not be encrypted", name)
	}
	return out, nil
}

// Set is the encrypted dotenv text with one value changed, its other lines as they were. file names it in a refusal.
func (p Program) Set(file string, sealed []byte, name, value string) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	index, err := json.Marshal([]string{name})
	if err != nil {
		return nil, err
	}
	copy, done, err := p.copyOf(sealed)
	if err != nil {
		return nil, fmt.Errorf("%s could not be changed", file)
	}
	defer done()
	if _, err := p.run(encoded, "set", "--input-type", "dotenv", "--output-type", "dotenv", "--value-stdin", copy, string(index)); err != nil {
		return nil, fmt.Errorf("%s could not be changed with this computer's key", file)
	}
	return os.ReadFile(copy)
}

// Reseal is the encrypted file for exactly the recipients, with a new data key; nil when it is for them already.
func (p Program) Reseal(file string, f Form, recipients []string) ([]byte, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	have := Recipients(text, f)
	add, remove := without(recipients, have), without(have, recipients)
	if len(add) == 0 && len(remove) == 0 {
		return nil, nil
	}
	copy, done, err := p.copyOf(text)
	if err != nil {
		return nil, err
	}
	defer done()
	args := []string{"rotate", "--input-type", f.read(), "--output-type", f.read()}
	if len(add) > 0 {
		args = append(args, "--add-age", strings.Join(add, ","))
	}
	if len(remove) > 0 {
		args = append(args, "--rm-age", strings.Join(remove, ","))
	}
	out, err := p.run(nil, append(args, copy)...)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be opened with this computer's key", file)
	}
	return out, nil
}

func without(all, drop []string) []string {
	var left []string
	for _, a := range all {
		found := false
		for _, d := range drop {
			found = found || a == d
		}
		if !found {
			left = append(left, a)
		}
	}
	return left
}
