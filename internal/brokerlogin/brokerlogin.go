// Package brokerlogin is how a program signs in to the pool's broker: with a key. A login is named by its credentials file
// (agent.json: a user and, where the file holds the key, its seed); a computer's own key lies beside it (agent.nk: an nkey
// seed) and is used before a seed in the file. Every sign-in with a login goes through here.
package brokerlogin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

// Credentials is a credentials file's content. A product box's name is read from its user name.
type Credentials struct {
	User string `json:"user"`
	Seed string `json:"seed,omitempty"`
}

// New is the sign-in with c alone.
func New(c Credentials) (Login, error) {
	key, err := nkeys.FromSeed([]byte(c.Seed))
	if err != nil {
		// Releases up to v0.20270101.4 look for these words in a product box's program before they give it a key.
		return Login{}, errors.New("fomo-login-seed: the seed in the credentials file is not a key")
	}
	return Login{Credentials: c, key: key}, nil
}

// Login is one sign-in: the credentials file's user, and the key in it or beside it.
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
	data, err := os.ReadFile(credentialsFile)
	switch {
	case err == nil:
		if json.Unmarshal(data, &l.Credentials) != nil || l.User == "" {
			return Login{}, fmt.Errorf("%s is not a credentials file", credentialsFile)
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
	case l.Seed == "":
		return Login{}, fmt.Errorf("%s holds no key to sign in with: on a computer run `ci-box computer set-up`", credentialsFile)
	default:
		if l, err = New(l.Credentials); err != nil {
			return Login{}, fmt.Errorf("%s: %w", credentialsFile, err)
		}
	}
	return l, nil
}

// Connect reaches the broker at url. A connection the broker later refuses, or one that reaches a broker which asks for
// no signature, is closed: whoever holds it dials anew.
func (l Login) Connect(url string, options ...nats.Option) (*nats.Conn, error) {
	if l.key == nil {
		return nil, errors.New("the login holds no key")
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
	return nats.Connect(url, append(key, options...)...)
}
