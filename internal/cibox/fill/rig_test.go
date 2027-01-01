package fill_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/enroll"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/fill"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/sops/sopstest"
)

// Every secret value of these tests holds this, so a leak of any of them is found by one search.
const mark = "sekrit"

const projects = `droplet = "example-factory"

[daily_limits]
spend_usd = 5
model_usd = 3

[[project]]
name = "one"
repository = "acme/one"
landing = false
identity = "agent-one"

[[project]]
name = "two"
repository = "acme/two"
landing = false
`

// repository is a made-up ops repository; behind is how far its checkouts say they are behind GitHub.
type repository struct {
	t      *testing.T
	root   string
	behind int
	sops   []byte
}

func newRepository(t *testing.T) *repository {
	t.Helper()
	r := &repository{t: t, root: t.TempDir(), sops: sopstest.Program(t)}
	recovery, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(r.root, "box.toml"), boxtest.CentralText)
	write(t, filepath.Join(r.root, "rights.toml"), "recovery = \""+recovery.Recipient().String()+"\"\n"+`
[identity.agent-one]
may = ["refresh", "set", "remove"]
keys = ["one.pem"]

[identity.agent-eva]
may = ["refresh"]
keys = ["eva.pem"]
`)
	return r
}

// computer is a computer with its own home folder and a checkout of the repository (the same folder for all).
type computer struct {
	*repository
	name, home string
	env        []string
	out        bytes.Buffer
	fetch      map[string][]byte // further downloads, by a part of their address
}

func (r *repository) computer(name string) *computer {
	c := &computer{repository: r, name: name, home: r.t.TempDir(), fetch: map[string][]byte{}}
	at := func(p string) string { return filepath.Join(c.home, p) }
	c.env = []string{"HOME=" + c.home, "USERPROFILE=" + c.home, "LOCALAPPDATA=" + at("local"), "APPDATA=" + at("roaming"), "XDG_CONFIG_HOME=" + at(".config")}
	return c
}

func (c *computer) where() cibox.Where {
	return cibox.Where{Root: c.root, Home: c.home, GOOS: runtime.GOOS, Environ: c.env}
}

// path is a place of the Factory's machine folder here.
func (c *computer) path(parts ...string) string {
	base, err := c.where().System().Base()
	if err != nil {
		c.t.Fatal(err)
	}
	return filepath.Join(append([]string{base}, parts...)...)
}

func (c *computer) config(parts ...string) string {
	return filepath.Join(append([]string{c.where().ConfigDir(), "efiongs-fomo"}, parts...)...)
}

func (c *computer) box() *cibox.Box {
	box, err := cibox.CentralBox(boxtest.CentralText, "box.toml", c.root)
	if err != nil {
		c.t.Fatal(err)
	}
	return box
}

func (c *computer) deps(extraEnv ...string) fill.Deps {
	where := c.where()
	where.Environ = append(append([]string{}, c.env...), extraEnv...)
	return fill.Deps{
		Box: c.box(), BoxFile: filepath.Join(c.root, "box.toml"), Where: where, Out: &c.out,
		Upstream: func(context.Context) (files.Upstream, error) { return files.Upstream{Behind: c.behind}, nil },
		Fetch: func(url string) ([]byte, error) {
			for part, data := range c.fetch {
				if strings.Contains(url, part) {
					return data, nil
				}
			}
			if strings.Contains(url, "getsops/sops") {
				return c.sops, nil
			}
			return nil, fs.ErrNotExist
		},
	}
}

// keys makes this computer's keys, as set-up does, and gives the words `computer add` takes.
func (c *computer) keys() []string {
	d := c.deps()
	made, err := computers.MakeKeys(d.Box.Credentials(d.Where), c.name)
	if err != nil {
		c.t.Fatal(err)
	}
	public, err := d.AgeKey()
	if err != nil {
		c.t.Fatal(err)
	}
	words := []string{c.name, "ssh=" + made.SSH, "age=" + public}
	for _, account := range computers.Accounts {
		words = append(words, account+"="+*made.Key(account))
	}
	return words
}

// add has this computer put the words in the list.
func (c *computer) add(words []string) {
	c.t.Helper()
	d := c.deps()
	if err := enroll.Add(context.Background(), enroll.Deps{Box: d.Box, Where: d.Where, Out: d.Out, Upstream: d.Upstream, Fetch: d.Fetch}, words); err != nil {
		c.t.Fatal(err, c.out.String())
	}
}

func (c *computer) setUp(o fill.Options, extraEnv ...string) error {
	c.out.Reset()
	o.Name = c.name
	return fill.SetUp(context.Background(), c.deps(extraEnv...), o)
}

func (c *computer) imports(o fill.ImportOptions) error {
	c.out.Reset()
	return fill.Import(context.Background(), c.deps(), o)
}

func (c *computer) status() string {
	c.t.Helper()
	c.out.Reset()
	if err := fill.Status(context.Background(), c.deps()); err != nil {
		c.t.Fatal(err)
	}
	return c.out.String()
}

// listed is the first computer: its keys made and listed, its files as an owner wrote them, and all of them imported.
func (r *repository) listed(name string) *computer {
	r.t.Helper()
	c := r.computer(name)
	c.add(c.keys())
	elsewhere := filepath.Join(c.home, "my", "pages-key")
	write(r.t, elsewhere, mark+"-pages\n")
	write(r.t, c.path("keys", "one.pem"), mark+"-one-key\n")
	write(r.t, c.path("keys", "eva.pem"), mark+"-eva-key\n")
	write(r.t, c.path("keys", "target-account"), mark+"-target\n")
	write(r.t, filepath.Join(c.home, ".ssh", "efiongs-fomo-ci-deploy"), mark+"-deploy\n")
	write(r.t, c.path("denylist"), mark+"-word\n")
	write(r.t, c.path("secrets", "settings.env"), "REGION=example-1\nPAGES_KEY_FILE="+elsewhere+"\n")
	write(r.t, c.path("secrets", "secrets.env"), "SHARED_TOKEN="+mark+"-shared\nQUOTED=\""+mark+" # kept\"\n")
	write(r.t, c.path("secrets", "settings.agent-one.env"), "APP_KEY_FILE="+c.path("keys", "one.pem")+"\n")
	write(r.t, c.path("secrets", "secrets.agent-one.env"), "ONE_TOKEN="+mark+"-one\n")
	write(r.t, c.path("secrets", "secrets.agent-eva.env"), "EVA_TOKEN="+mark+"-eva\n")
	// As on a real computer, set-up runs before the import: it writes the pointer.
	if err := c.setUp(fill.Options{}); err != nil {
		r.t.Fatal(err, c.out.String())
	}
	if err := c.imports(fill.ImportOptions{Plain: []string{"all"}}); err != nil {
		r.t.Fatal(err, c.out.String())
	}
	return c
}

// added is an empty computer that the first has added.
func (r *repository) added(first *computer, name string) *computer {
	c := r.computer(name)
	first.add(c.keys())
	return c
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tree is every file below dir with its content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			all[p] = read(t, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// noValueIn fails for each file below dir that holds a secret value.
func noValueIn(t *testing.T, dir string) {
	t.Helper()
	for file, text := range tree(t, dir) {
		if strings.Contains(text, mark) {
			t.Error("a readable value is in " + file)
		}
	}
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// checkoutAsOnWindows turns the repository's line endings into what git on Windows checks out.
func checkoutAsOnWindows(t *testing.T, root string) {
	t.Helper()
	for file, text := range tree(t, root) {
		write(t, file, strings.ReplaceAll(text, "\n", "\r\n"))
	}
}
