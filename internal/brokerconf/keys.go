package brokerconf

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/nats-io/nkeys"

	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// users are an account's login and, beside it, each listed computer's key for it, all with the same permissions.
func (l Logins) users(c Credentials, account, permissions string) string {
	more := ""
	if permissions != "" {
		more = ", permissions: " + permissions
	}
	out := []string{l.entry(c, more)}
	for _, computer := range l.Computers {
		out = append(out, fmt.Sprintf("{nkey: %q%s}", *computer.Key(account), more))
	}
	return strings.Join(out, ", ")
}

// entry is one static login in the config: its public key, with more after it.
func (l Logins) entry(c Credentials, more string) string {
	return fmt.Sprintf("{nkey: %q%s}", l.publics[c.User], more)
}

// newKey puts a new key, its seed drawn from r, in c.
func (l *Logins) newKey(c *Credentials, r io.Reader) error {
	raw := make([]byte, 32)
	if _, err := io.ReadFull(r, raw); err != nil {
		return err
	}
	kp, err := nkeys.FromRawSeed(nkeys.PrefixByteUser, raw)
	if err != nil {
		return err
	}
	seed, err := kp.Seed()
	if err != nil {
		return err
	}
	public, err := kp.PublicKey()
	if err != nil {
		return err
	}
	c.Seed = string(seed)
	if l.publics == nil {
		l.publics = map[string]string{}
	}
	l.publics[c.User] = public
	return nil
}

// static are l's static logins, the product boxes' among them.
func (l *Logins) static() []*Credentials {
	var all []*Credentials
	for _, s := range l.named() {
		all = append(all, s.login)
	}
	for i := range l.Boxes {
		all = append(all, l.Boxes[i].each()...)
	}
	return all
}

// keyLines name the login of each public key in the config, which a key alone does not: a rewrite reads them.
func (l *Logins) keyLines() string {
	var out strings.Builder
	for _, c := range l.static() {
		fmt.Fprintf(&out, "# login %s %s\n", c.User, l.publics[c.User])
	}
	return out.String()
}

var (
	writtenKey    = regexp.MustCompile(`(?m)^# login ([a-z0-9-]+) (U[A-Z2-7]{55})$`)
	writtenIssuer = regexp.MustCompile(`issuer: "(A[A-Z2-7]{55})"`)
	writtenBox    = regexp.MustCompile(`(?m)^  "BOX_([a-z0-9-]+)" \{$`)
)

// Rewrite is the config old, as Text wrote it, for the computers of list: every login, the issuer and the product boxes
// stay as they are. It reads them from old, which is the one place that has them all. No error holds a part of it.
func Rewrite(old string, b pool.Broker, list computers.List) (string, error) {
	publics := map[string]string{}
	for _, m := range writtenKey.FindAllStringSubmatch(old, -1) {
		publics[m[1]] = m[2]
	}
	issuer := writtenIssuer.FindStringSubmatch(old)
	if issuer == nil || !nkeys.IsValidPublicAccountKey(issuer[1]) {
		return "", errors.New("the broker's config names no issuer")
	}
	l := Logins{Computers: list, issuer: issuer[1], publics: publics}
	var missing []string
	take := func(c *Credentials, user string) {
		c.User = user
		if publics[user] == "" {
			missing = append(missing, user)
		}
	}
	for _, s := range l.named() {
		take(s.login, s.user)
	}
	for _, m := range writtenBox.FindAllStringSubmatch(old, -1) {
		box := BoxLogins{Box: m[1]}
		for i, user := range boxUsers {
			take(box.each()[i], user+"-"+box.Box)
		}
		l.Boxes = append(l.Boxes, box)
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("the broker's config lacks the logins %s", strings.Join(missing, ", "))
	}
	return Text(b, l)
}
