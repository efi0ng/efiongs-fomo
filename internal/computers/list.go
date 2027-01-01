// Package computers is the list of the computers that sign in to the Factory, computers.toml beside a box file, and the
// keys a computer makes for itself. The list holds public keys only; the private halves never leave their computer.
package computers

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/nats-io/nkeys"
)

// FileName is the list's name, beside the box file and on the central Droplet beside its copy of the box file.
const FileName = "computers.toml"

// Computer is one computer's public keys: one for the broker account of each login it uses, and one for ssh to pods.
type Computer struct {
	Name    string `toml:"name"`
	Agent   string `toml:"agent"`
	Monitor string `toml:"monitor"`
	Owner   string `toml:"owner"`
	Driver  string `toml:"driver"`
	SSH     string `toml:"ssh"`
	// Age is the computer's public age key, when it has one.
	Age string `toml:"age,omitempty"`
}

// Accounts are the logins a computer has a key for, by the name of their credentials files.
var Accounts = []string{"agent", "monitor", "owner", "driver"}

// Key is where c keeps the public key of the account's login.
func (c *Computer) Key(account string) *string {
	return map[string]*string{"agent": &c.Agent, "monitor": &c.Monitor, "owner": &c.Owner, "driver": &c.Driver}[account]
}

var (
	name = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	// The line goes into a pod's authorized_keys and into the pool's settings: nothing but a key and a plain comment.
	sshLine = regexp.MustCompile(`^ssh-ed25519 [A-Za-z0-9+/]{68}( [A-Za-z0-9._@-]+)?$`)
)

// Check refuses a computer whose name or any key is not usable. No error holds what was given: it may be a private key
// pasted by mistake.
func (c Computer) Check() error {
	if !name.MatchString(c.Name) {
		return errors.New("a computer's name is lower-case letters, digits and -")
	}
	for _, account := range Accounts {
		if !nkeys.IsValidPublicUserKey(*c.Key(account)) {
			return fmt.Errorf("%s: %s is not a public user key (it starts with U)", c.Name, account)
		}
	}
	if !sshLine.MatchString(c.SSH) {
		return fmt.Errorf("%s: ssh is not an ssh-ed25519 public key", c.Name)
	}
	if _, err := base64.StdEncoding.DecodeString(strings.Fields(c.SSH)[1]); err != nil {
		return fmt.Errorf("%s: ssh is not an ssh-ed25519 public key", c.Name)
	}
	if c.Age != "" && !strings.HasPrefix(c.Age, "age1") {
		return fmt.Errorf("%s: age is not a public age key (it starts with age1)", c.Name)
	}
	return nil
}

// List is the computers, in the file's order.
type List []Computer

type file struct {
	Computers []Computer `toml:"computer"`
}

// Parse reads a list and refuses an unusable computer, a name twice and a key twice. A key this release does not know is
// passed over, so an older server still reads a newer list; one that is needed and misspelt is missed, and so refused.
func Parse(text []byte) (List, error) {
	var f file
	if _, err := toml.Decode(string(text), &f); err != nil {
		return nil, errors.New("the list of computers is not TOML")
	}
	seen := map[string]bool{}
	for _, c := range f.Computers {
		if err := c.Check(); err != nil {
			return nil, err
		}
		values := []string{c.Name, strings.Fields(c.SSH)[1]}
		for _, account := range Accounts {
			values = append(values, *c.Key(account))
		}
		for _, v := range values {
			if seen[v] {
				return nil, fmt.Errorf("%s: its name or one of its keys is in the list already", c.Name)
			}
			seen[v] = true
		}
	}
	return f.Computers, nil
}

// Read is the list in the file at path; found is false when there is no file.
func Read(path string) (list List, found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if list, err = Parse(data); err != nil {
		return nil, true, fmt.Errorf("%s: %w", path, err)
	}
	return list, true, nil
}

// ReadForRewrite is Read for a caller that writes the file again: a key this release does not know would be dropped, so
// a file that has one is refused.
func ReadForRewrite(path string) (List, error) {
	list, found, err := Read(path)
	if err != nil || !found {
		return list, err
	}
	var f file
	meta, err := toml.DecodeFile(path, &f)
	if err != nil {
		return nil, err
	}
	if len(meta.Undecoded()) > 0 {
		return nil, fmt.Errorf("%s has settings this release does not know, which rewriting it would drop: take the newer release first", path)
	}
	return list, nil
}

// Text is the list as its file holds it.
func (l List) Text() (string, error) {
	var b bytes.Buffer
	b.WriteString("# The computers that sign in to the Factory, public keys only. `ci-box computer add` writes it.\n")
	enc := toml.NewEncoder(&b)
	enc.Indent = ""
	if err := enc.Encode(file{l}); err != nil {
		return "", err
	}
	return b.String(), nil
}

// With is the list with c added, or put in the place of the computer of its name; replaced says which. An age key the
// list has stays when c brings none. A key that is another computer's is refused.
func (l List) With(c Computer) (out List, replaced bool, err error) {
	out = slices.Clone(l)
	if i := slices.IndexFunc(out, func(x Computer) bool { return x.Name == c.Name }); i >= 0 {
		if c.Age == "" {
			c.Age = out[i].Age
		}
		out[i], replaced = c, true
	} else {
		out = append(out, c)
	}
	text, err := out.Text()
	if err != nil {
		return nil, false, err
	}
	_, err = Parse([]byte(text))
	return out, replaced, err
}

// SSHKeys are the computers' public ssh keys, in the list's order.
func (l List) SSHKeys() []string {
	var keys []string
	for _, c := range l {
		keys = append(keys, c.SSH)
	}
	return keys
}

// Holds is whether one computer of l has every key of c, whatever their names and the ssh keys' comments.
func (l List) Holds(c Computer) bool {
	ssh := func(line string) string {
		return strings.Join(strings.Fields(line)[:min(2, len(strings.Fields(line)))], " ")
	}
	return slices.ContainsFunc(l, func(x Computer) bool {
		return x.Agent == c.Agent && x.Monitor == c.Monitor && x.Owner == c.Owner && x.Driver == c.Driver && ssh(x.SSH) == ssh(c.SSH)
	})
}

// Missing are the names in l that other does not have.
func (l List) Missing(other List) []string {
	var names []string
	for _, c := range l {
		if !slices.ContainsFunc(other, func(x Computer) bool { return x.Name == c.Name }) {
			names = append(names, c.Name)
		}
	}
	return names
}
