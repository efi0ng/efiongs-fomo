// Package enroll is `ci-box computer set-up` and `add`: set-up makes this computer's keys and its files (from the ops
// repository, package fill, and of the running server), and add puts a computer's public keys in the list beside the box
// file, which `ci-box box push` sends to the server.
package enroll

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"filippo.io/age"
	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/fill"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// ErrRefused is a command that ended with its reason on the output.
var ErrRefused = errors.New("refused")

// storeFile is the log store's settings in the credentials folder.
const storeFile = "cistore.toml"

// Deps is what the commands use outside their own decisions.
type Deps struct {
	Box     *cibox.Box
	Where   cibox.Where
	Tailnet tailnet.Reader
	SSH     remote.Runner
	// DevPods writes the dev-pod machine file from the folder's files and gives its path.
	DevPods func() (string, error)
	Out     io.Writer
	// BoxFile, Dir, Upstream and Fetch are fill.Deps' own.
	BoxFile, Dir string
	Upstream     func(context.Context) (files.Upstream, error)
	Fetch        func(url string) ([]byte, error)
}

func (d Deps) fill() fill.Deps {
	return fill.Deps{Box: d.Box, BoxFile: d.BoxFile, Where: d.Where, Dir: d.Dir, Out: d.Out, Upstream: d.Upstream, Fetch: d.Fetch}
}

func (d Deps) say(format string, a ...any) { fmt.Fprintf(d.Out, format+"\n", a...) }

var notInName = regexp.MustCompile(`[^a-z0-9-]+`)

// DefaultName is a computer's name from its host name.
func DefaultName(host string) string {
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	return strings.Trim(notInName.ReplaceAllString(host, "-"), "-")
}

// SetUp makes this computer's keys, once, prints the command that lists it, fills its files from the ops repository and
// writes its files of the running server. The keys are never remade and no login file is touched.
func SetUp(ctx context.Context, d Deps, o fill.Options) error {
	if err := d.fill().SayIdentity(); err != nil {
		return err
	}
	folder := d.Box.Credentials(d.Where)
	c, err := computers.MakeKeys(folder, o.Name)
	if err != nil {
		return err
	}
	if c.Age, err = d.fill().AgeKey(); err != nil {
		return err
	}
	d.say("this computer's keys are in %s; they never leave it. Its public lines, for the list:", folder)
	words := []string{"ci-box computer add", c.Name}
	for _, account := range computers.Accounts {
		words = append(words, account+"="+*c.Key(account))
	}
	d.say("%s \"ssh=%s\" age=%s", strings.Join(words, " "), c.SSH, c.Age)
	if err := fill.SetUp(ctx, d.fill(), o); err != nil {
		d.say("%v", err)
		return ErrRefused
	}
	if err := d.serverFiles(ctx, folder); err != nil {
		d.say("%v; run `ci-box computer set-up` again", err)
		return ErrRefused
	}
	return nil
}

// serverFiles writes this computer's pool, log store and dev-pod files for the running server: the live one, never a
// trial. Nothing secret is read from it: its pool settings name files and keys only.
func (d Deps) serverFiles(ctx context.Context, folder string) error {
	name := d.Box.Droplet.Name
	status, err := d.Tailnet.Status(ctx)
	if err != nil {
		return fmt.Errorf("could not ask Tailscale about %s%s", name, already(nil))
	}
	peer, ok := status.Find(name)
	if !ok {
		return fmt.Errorf("%s is not on the tailnet%s", name, already(nil))
	}
	file := path.Join(d.Box.Pool.Dir, cibox.PoolConfigName)
	text, err := remote.Get(ctx, d.SSH, peer.IP, file)
	if err != nil {
		return fmt.Errorf("%s could not be read on %s%s", file, name, already(nil))
	}
	var server pool.Config
	if _, err := toml.Decode(string(text), &server); err != nil || !plainBroker(server.Broker.URL) {
		// The address is never shown: one with a login in it holds a secret.
		return fmt.Errorf("%s on %s does not name the broker as nats://host:port and nothing more", file, name)
	}
	at := func(file string) string { return filepath.ToSlash(filepath.Join(folder, file)) }
	// The server's own file may still hold its address, which a new server would not keep: these files hold its name.
	broker, err := byName(server.Broker.URL, peer.DNS)
	if err != nil {
		return err
	}
	local, err := poolfile.WithCredentials(cibox.LF(string(text)), at(brokerconf.MonitorCred))
	if err != nil {
		return err
	}
	if local, err = poolfile.WithBrokerURL(local, broker); err != nil {
		return err
	}
	store := cibox.StoreClient(d.Box.StoreKeys(), broker, at(brokerconf.DriverCred))
	var written []string
	for _, f := range []struct{ name, text string }{{cibox.PoolConfigName, local}, {storeFile, store}} {
		if err := privatefile.Write(filepath.Join(folder, f.name), []byte(f.text)); err != nil {
			return fmt.Errorf("%s could not be written%s", f.name, already(written))
		}
		written = append(written, f.name)
	}
	d.say("%s written for %s (broker %s)", strings.Join(written, " and "), name, strconv.Quote(broker))
	found, err := d.DevPods()
	if err != nil {
		return fmt.Errorf("the dev-pod machine file was not written: %w%s", err, already(written))
	}
	d.say("dev-pod machine file: %s", found)
	return nil
}

// already names the files a set-up that failed had written.
func already(written []string) string {
	if len(written) == 0 {
		return "; none of its files was written"
	}
	return "; already written: " + strings.Join(written, ", ")
}

// byName is the broker's address at the server's tailnet name, on the port address gives.
func byName(address, dns string) (string, error) {
	if dns == "" {
		return "", errors.New("the tailnet gives the server no name: switch MagicDNS on in Tailscale's console")
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", errors.New("the broker's address cannot be read")
	}
	return "nats://" + net.JoinHostPort(dns, u.Port()), nil
}

func plainBroker(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "nats" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Host, ",") {
		return false
	}
	host, port, err := net.SplitHostPort(u.Host)
	return err == nil && host != "" && port != ""
}

// Add puts the computer of words (a name, then agent=, monitor=, owner=, driver=, ssh= and age=) in the list beside
// the box file, in the place of one of the same name, and encrypts the repository's secrets for the list's computers.
// Giving a computer access is no identity's to do: with one it is refused.
func Add(ctx context.Context, d Deps, words []string) error {
	refuse := func(err error) error {
		d.say("%v; nothing was written", err)
		return ErrRefused
	}
	if err := d.fill().SayIdentity(); err != nil {
		return refuse(err)
	}
	if name, from, err := d.fill().Identity(); err != nil {
		return refuse(err)
	} else if name != "" {
		return refuse(fmt.Errorf("the owner adds a computer, by hand, with no identity: this one is %s (from %s)", name, from))
	}
	c, err := parse(words)
	if err == nil {
		err = c.Check()
	}
	if err == nil && c.Age != "" {
		if _, bad := age.ParseHybridRecipient(c.Age); bad != nil {
			err = fmt.Errorf("%s: age is not a public age key (it starts with age1)", c.Name)
		}
	}
	if err != nil {
		return refuse(err)
	}
	file := filepath.Join(d.Box.Root, computers.FileName)
	before, err := computers.ReadForRewrite(file)
	if err != nil {
		return refuse(err)
	}
	list, replaced, err := before.With(c)
	if err != nil {
		return refuse(err)
	}
	write, err := fill.Reseal(ctx, d.fill(), list, "")
	if err != nil {
		d.say("%v", err)
		return ErrRefused
	}
	sealed := len(write)
	changed := !replaced || !slices.Equal(before, list)
	if changed {
		text, err := list.Text()
		if err != nil {
			return err
		}
		write = append(write, privatefile.File{Path: file, Data: []byte(text)})
	}
	if len(write) == 0 {
		d.say("%s is in %s with these keys already: unchanged", c.Name, file)
		return nil
	}
	if err := privatefile.WriteAll(write); err != nil {
		return fmt.Errorf("%s could not be written: %w", file, err)
	}
	done := "added to " + file
	switch {
	case !changed:
		done = "is in " + file + " already"
	case replaced:
		done = replacement(before, list, c.Name, file)
	}
	d.say("%s %s (computers listed: %d); commit it to the default branch, push it to GitHub, then `ci-box box push`", c.Name, done, len(list))
	if sealed > 0 {
		d.say("%d encrypted files are now for the listed computers: commit them with the list", sealed)
	}
	return nil
}

// replacement says what changed for the computer of name, which the list held already: only other broker or ssh keys
// stop anything from working.
func replacement(before, after computers.List, name, file string) string {
	named := func(l computers.List) computers.Computer {
		return l[slices.IndexFunc(l, func(x computers.Computer) bool { return x.Name == name })]
	}
	was, is := named(before), named(after)
	switch {
	case !computers.List{was}.Holds(is):
		return "was listed with other keys in " + file + ": they are REPLACED, and the old ones stop working at the next push"
	case was.Age == "":
		return "was listed in " + file + " with these keys and no age key, which is added: no key is replaced"
	case was.Age != is.Age:
		return "was listed in " + file + " with these keys and another age key, which is replaced: its other keys stay"
	}
	return "was listed in " + file + " with these keys: only its ssh key's comment changed"
}

// parse reads the words of `computer add`. No error holds a given value: it may be a private key pasted by mistake.
func parse(words []string) (computers.Computer, error) {
	var c computers.Computer
	bad := errors.New("computer add takes NAME agent=U... monitor=U... owner=U... driver=U... \"ssh=ssh-ed25519 ...\" [age=age1...]")
	if n := len(words) - 2 - len(computers.Accounts); n != 0 && n != 1 {
		return c, bad
	}
	c.Name = words[0]
	for _, word := range words[1:] {
		key, value, ok := strings.Cut(word, "=")
		field := c.Key(key)
		switch key {
		case "ssh":
			field = &c.SSH
		case "age":
			field = &c.Age
		}
		if !ok || field == nil || *field != "" {
			return computers.Computer{}, bad
		}
		*field = value
	}
	if c.SSH == "" {
		return computers.Computer{}, bad
	}
	return c, nil
}
