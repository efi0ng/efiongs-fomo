package brokerconf

import (
	"errors"
	"fmt"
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
	out := []string{fmt.Sprintf("{user: %q, password: %q%s}", c.User, c.Password, more)}
	for _, computer := range l.Computers {
		out = append(out, fmt.Sprintf("{nkey: %q%s}", *computer.Key(account), more))
	}
	return strings.Join(out, ", ")
}

var (
	writtenLogin  = regexp.MustCompile(`user: "([a-z0-9-]+)", password: "([0-9a-f]+)"`)
	writtenIssuer = regexp.MustCompile(`issuer: "(A[A-Z2-7]{55})"`)
	writtenBox    = regexp.MustCompile(`(?m)^  "BOX_([a-z0-9-]+)" \{$`)
)

// Rewrite is the config old, as Text wrote it, for the computers of list: every login, the issuer and the product boxes
// stay as they are. It reads them from old, which is the one place that has them all. No error holds a part of it.
func Rewrite(old string, b pool.Broker, list computers.List) (string, error) {
	passwords := map[string]string{}
	for _, m := range writtenLogin.FindAllStringSubmatch(old, -1) {
		passwords[m[1]] = m[2]
	}
	issuer := writtenIssuer.FindStringSubmatch(old)
	if issuer == nil || !nkeys.IsValidPublicAccountKey(issuer[1]) {
		return "", errors.New("the broker's config names no issuer")
	}
	l := Logins{Computers: list, issuer: issuer[1]}
	var missing []string
	take := func(c *Credentials, user string) {
		c.User, c.Password = user, passwords[user]
		if c.Password == "" {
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

// Login is the static login of user in the config old, as Text wrote it: the box itself has some logins only there.
func Login(old, user string) (Credentials, error) {
	for _, m := range writtenLogin.FindAllStringSubmatch(old, -1) {
		if m[1] == user {
			return Credentials{User: m[1], Password: m[2]}, nil
		}
	}
	return Credentials{}, fmt.Errorf("the broker's config has no login %s", user)
}
