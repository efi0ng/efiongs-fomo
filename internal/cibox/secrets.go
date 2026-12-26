package cibox

import (
	"context"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/envfile"
)

// SecretPairs are the lines of a box's secrets file: each named setting that the computer has, in order, and for the live box the GitHub App's and the
// caretaker's key files at their places on the box (never this computer's paths).
func (b *Box) SecretPairs(get func(name string) string, names []string, live bool) []envfile.Pair {
	var pairs []envfile.Pair
	for _, n := range names {
		if v := get(n); v != "" {
			pairs = append(pairs, envfile.Pair{Key: n, Value: v})
		}
	}
	if live {
		if get(b.Secrets.AppKeyFile) != "" {
			pairs = append(pairs, envfile.Pair{Key: b.Secrets.AppKeyFile, Value: b.AppKey()})
		}
		for _, k := range b.CaretakerKeys() {
			if get(k.Setting) != "" {
				pairs = append(pairs, envfile.Pair{Key: k.Setting, Value: k.OnBox})
			}
		}
	}
	return pairs
}

// AppRefusal is why the GitHub App in the computer's secrets may not be the box's (it is not the landing bot, or cannot sign in), "" when it may.
func (b *Box) AppRefusal(ctx context.Context, get func(name string) string, login func(ctx context.Context, clientID, keyFile string) (string, error)) string {
	who, err := login(ctx, get(b.Daemon.ClientIDSecret), get(b.Secrets.AppKeyFile))
	if err != nil {
		return fmt.Sprintf("the GitHub App in .env could not sign in: %v", err)
	}
	if who != b.Landing.BotLogin {
		return fmt.Sprintf("the GitHub App in .env signs in as %s; the box's daemon must be %s", who, b.Landing.BotLogin)
	}
	return ""
}

// LF is text with Windows and old Mac line ends as line feeds: the box is Linux.
func LF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
