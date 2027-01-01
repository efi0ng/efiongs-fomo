// Package brokerlogin is how a program signs in to the pool's broker: with a key or with a password. A login is named by
// its credentials file (agent.json: a user and a password, or a user and the seed of a key in the password's place); a
// computer's own key lies beside it (agent.nk: an nkey seed). The key is used where the broker takes it, the password until then. Every sign-in with a login goes through here.
package brokerlogin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

// Credentials is a credentials file's content. A product box's name is read from its user name.
type Credentials struct {
	User     string `json:"user"`
	Password string `json:"password,omitempty"`
	// Seed is the login's key, where the broker was made with keys in place of passwords.
	Seed string `json:"seed,omitempty"`
}

// BadSeed is what a program says of a credentials file whose seed is no key. A program that holds these words reads a
// key from a credentials file: a start looks for them in the release it installs.
const BadSeed = "fomo-login-seed: the seed in the credentials file is not a key"

// New is the sign-in with c alone.
func New(c Credentials) (Login, error) {
	l := Login{Credentials: c}
	if c.Seed == "" {
		return l, nil
	}
	var err error
	if l.key, err = nkeys.FromSeed([]byte(c.Seed)); err != nil {
		return Login{}, errors.New(BadSeed)
	}
	return l, nil
}

// Login is one sign-in: the credentials file's user and password, the key in it or beside it, or both.
type Login struct {
	Credentials
	key nkeys.KeyPair
}

// KeyFile is where the key of the login in credentialsFile lies.
func KeyFile(credentialsFile string) string {
	return strings.TrimSuffix(credentialsFile, ".json") + ".nk"
}

// Present is whether there is a credentials file or a key to sign in with.
func Present(credentialsFile string) bool {
	for _, file := range []string{credentialsFile, KeyFile(credentialsFile)} {
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// Load reads the login of credentialsFile. No error holds any part of either file.
func Load(credentialsFile string) (Login, error) {
	var l Login
	unusable := fmt.Errorf("%s is not a credentials file", credentialsFile)
	data, err := os.ReadFile(credentialsFile)
	switch {
	case err == nil:
		if json.Unmarshal(data, &l.Credentials) != nil || l.User == "" {
			return Login{}, unusable
		}
	case !errors.Is(err, fs.ErrNotExist):
		return Login{}, err
	}
	seed, keyErr := os.ReadFile(KeyFile(credentialsFile))
	switch {
	case keyErr == nil:
		if l.key, err = nkeys.FromSeed(bytes.TrimSpace(seed)); err != nil {
			return Login{}, fmt.Errorf("%s does not hold a key", KeyFile(credentialsFile))
		}
	case !errors.Is(keyErr, fs.ErrNotExist):
		return Login{}, keyErr
	case data == nil:
		return Login{}, err // neither file is there
	case l.Seed != "":
		if l, err = New(l.Credentials); err != nil {
			return Login{}, fmt.Errorf("%s: %w", credentialsFile, err)
		}
	case l.Password == "":
		return Login{}, unusable
	}
	return l, nil
}

// Connect reaches the broker at url. With both, the key is tried first and the password is used while the broker does not
// take the key. A connection that signed in with a key and is later refused, or reaches a broker that knows no keys, is
// closed: whoever holds it dials anew, and the choice is made again.
func (l Login) Connect(url string, options ...nats.Option) (*nats.Conn, error) {
	password := nats.UserInfo(l.User, l.Password)
	if l.key == nil {
		return nats.Connect(url, append([]nats.Option{password}, options...)...)
	}
	public, err := l.key.PublicKey()
	if err != nil {
		return nil, errors.New("the login's key cannot be used")
	}
	key := []nats.Option{nats.Nkey(public, l.key.Sign), nats.ReconnectErrHandler(func(nc *nats.Conn, err error) {
		if errors.Is(err, nats.ErrNkeysNotSupported) {
			nc.Close()
		}
	})}
	if l.Password == "" {
		return nats.Connect(url, append(key, options...)...)
	}
	asked := nats.GetDefaultOptions()
	for _, option := range options {
		if err := option(&asked); err != nil {
			return nil, err
		}
	}
	// A first connect that retries in the background would hide the refusal from here.
	firstTry := func(o *nats.Options) error { o.RetryOnFailedConnect = false; return nil }
	nc, err := nats.Connect(url, slices.Concat(key, options, []nats.Option{firstTry})...)
	if err == nil || (!asked.RetryOnFailedConnect && !refused(err)) {
		return nc, err
	}
	return nats.Connect(url, append([]nats.Option{password}, options...)...)
}

// refused is whether the broker was reached and did not take the key. Not only an authorization error says so: a
// refusal the sign-in check is too slow to give reads as a timeout. A broker that cannot be dialled refused nothing.
func refused(err error) bool {
	var dial *net.OpError
	return !errors.Is(err, nats.ErrNoServers) && !(errors.As(err, &dial) && dial.Op == "dial")
}
