// Package enroll is `ci-box computer`: it makes this computer's keys and its files of the running server, and puts a
// computer's public keys in the list beside the box file, which `ci-box box push` sends to the server.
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

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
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
}

func (d Deps) say(format string, a ...any) { fmt.Fprintf(d.Out, format+"\n", a...) }

var notInName = regexp.MustCompile(`[^a-z0-9-]+`)

// DefaultName is a computer's name from its host name.
func DefaultName(host string) string {
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	return strings.Trim(notInName.ReplaceAllString(host, "-"), "-")
}

// SetUp makes this computer's keys, once, prints the command that lists it, and writes its files of the running server.
// The keys are never remade and no login file is touched.
func SetUp(ctx context.Context, d Deps, name string) error {
	folder := d.Box.Credentials(d.Where)
	c, err := computers.MakeKeys(folder, name)
	if err != nil {
		return err
	}
	d.say("this computer's keys are in %s; they never leave it. Its public lines, for the list:", folder)
	words := []string{"ci-box computer add", c.Name}
	for _, account := range computers.Accounts {
		words = append(words, account+"="+*c.Key(account))
	}
	d.say("%s \"ssh=%s\"", strings.Join(words, " "), c.SSH)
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
	local, err := poolfile.WithCredentials(cibox.LF(string(text)), at(brokerconf.MonitorCred))
	if err != nil {
		return err
	}
	store := cibox.StoreClient(d.Box.StoreKeys(), server.Broker.URL, at(brokerconf.DriverCred))
	var written []string
	for _, f := range []struct{ name, text string }{{cibox.PoolConfigName, local}, {storeFile, store}} {
		if err := privatefile.Write(filepath.Join(folder, f.name), []byte(f.text)); err != nil {
			return fmt.Errorf("%s could not be written%s", f.name, already(written))
		}
		written = append(written, f.name)
	}
	d.say("%s written for %s (broker %s)", strings.Join(written, " and "), name, strconv.Quote(server.Broker.URL))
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

func plainBroker(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "nats" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Host, ",") {
		return false
	}
	host, port, err := net.SplitHostPort(u.Host)
	return err == nil && host != "" && port != ""
}

// Add puts the computer of words (a name, then agent=, monitor=, owner=, driver= and ssh=) in the list beside the box
// file, in the place of one of the same name.
func Add(d Deps, words []string) error {
	c, err := parse(words)
	if err == nil {
		err = c.Check()
	}
	if err != nil {
		d.say("%v; nothing was written", err)
		return ErrRefused
	}
	file := filepath.Join(d.Box.Root, computers.FileName)
	before, err := computers.ReadForRewrite(file)
	if err != nil {
		d.say("%v; nothing was written", err)
		return ErrRefused
	}
	list, replaced, err := before.With(c)
	if err != nil {
		d.say("%v; nothing was written", err)
		return ErrRefused
	}
	if replaced && slices.Equal(before, list) {
		d.say("%s is in %s with these keys already: unchanged", c.Name, file)
		return nil
	}
	text, err := list.Text()
	if err != nil {
		return err
	}
	if err := privatefile.Write(file, []byte(text)); err != nil {
		return fmt.Errorf("%s could not be written", file)
	}
	done := "added to " + file
	if replaced {
		done = "was listed with other keys in " + file + ": they are REPLACED, and the old ones stop working at the next push"
	}
	d.say("%s %s (computers listed: %d); commit it to the default branch, push it to GitHub, then `ci-box box push`", c.Name, done, len(list))
	return nil
}

// parse reads the words of `computer add`. No error holds a given value: it may be a private key pasted by mistake.
func parse(words []string) (computers.Computer, error) {
	var c computers.Computer
	bad := errors.New("computer add takes NAME agent=U... monitor=U... owner=U... driver=U... \"ssh=ssh-ed25519 ...\"")
	if len(words) != 2+len(computers.Accounts) {
		return c, bad
	}
	c.Name = words[0]
	for _, word := range words[1:] {
		key, value, ok := strings.Cut(word, "=")
		field := c.Key(key)
		if key == "ssh" {
			field = &c.SSH
		}
		if !ok || field == nil || *field != "" {
			return computers.Computer{}, bad
		}
		*field = value
	}
	return c, nil
}
