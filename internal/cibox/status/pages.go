package status

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// reader is a Tailscale login: never a character the server's matcher or its quotes would read as more.
var reader = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)

// pagesState is one call, names only.
func (d Deps) pagesState() string {
	b, p := d.Box, d.Box.Pages
	return fmt.Sprintf(`echo "state=$(systemctl is-active %s 2>&1 | head -n 1)"
test -e %s && echo key=yes || echo key=no
grep '^%s=' %s 2>/dev/null | tail -n 1 | sed 's/^/reader=/'
echo "applied=$(grep -o 'Tailscale-User-Login "[^"]*"' %s 2>/dev/null | head -n 1 | cut -d'"' -f2)"
git -c safe.directory='*' -C %s rev-parse --verify --quiet HEAD >/dev/null 2>&1 && echo cloned=yes || echo cloned=no
tailscale serve status --json 2>/dev/null | grep -qF %s && echo served=yes || echo served=no
`, p.Service, p.Key(), p.ReaderSetting, b.SettingsFile(), p.Caddyfile(), p.Root, p.Socket())
}

// pagesLine is the `pages` line: running only when the service is up, the copy is cloned and `tailscale serve` shows
// the socket; else off or not ready, and why; and whether the box's Tailscale name is the one the links use.
func (d Deps) pagesLine(ctx context.Context, ip, boxDNS string) string {
	text, ok := d.ask(ctx, ip, "bash -s", []byte(d.pagesState()))
	if !ok {
		return "pages: can't tell (no answer from the box)"
	}
	state := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if k, v, found := strings.Cut(line, "="); found {
			state[k] = v
		}
	}
	return PagesLine(state, boxDNS, d.LinksHost(), d.Box.Pages.ReaderSetting, d.Box.Pages.KeyFileSecret, d.Box.Pages.Service, d.Box.Pages.PullService, d.CommandName)
}

// readerOf is the login in a `NAME=value` line of the box's settings, "" when the line is not a login the server may be given.
func readerOf(line string) string {
	values, err := secretfile.Parse(line, "")
	if err != nil {
		return ""
	}
	for _, v := range values {
		if reader.MatchString(v) {
			return v
		}
	}
	return ""
}

// PagesLine is the line from the box's answer (its state words); expected is the name the links use.
func PagesLine(state map[string]string, boxDNS, expected, readerKey, keyKey, service, pull, command string) string {
	readerLine, haveReader := state["reader"]
	var line string
	switch {
	case state["key"] != "yes":
		line = fmt.Sprintf("pages: off (no read key on the box: set %s here and run `%s secrets push`)", keyKey, command)
	case !haveReader:
		line = fmt.Sprintf("pages: off, every request refused (%s is not set: `%s settings set %s=<Tailscale login>`)", readerKey, command, readerKey)
	case readerOf(readerLine) == "":
		line = fmt.Sprintf("pages: off, every request refused (%s is not a Tailscale login: `%s settings set %s=<Tailscale login>`)", readerKey, command, readerKey)
	case state["state"] != "active":
		word := state["state"]
		if word == "" {
			word = "unknown"
		}
		line = fmt.Sprintf("pages: not running (%s; `journalctl -u %s` on the box)", word, service)
	case state["cloned"] != "yes":
		line = fmt.Sprintf("pages: not ready (the copy is not cloned yet; `journalctl -u %s` on the box)", pull)
	case state["served"] != "yes":
		line = "pages: not ready (`tailscale serve` does not show the socket; `tailscale serve status` on the box; it may need enabling on the tailnet)"
	default:
		line = "pages: running"
	}
	if applied, has := state["applied"]; state["key"] == "yes" && has && applied != readerOf(readerLine) {
		who := applied
		if who == "" {
			who = "nobody"
		}
		line += fmt.Sprintf("; reader change pending until the next provisioning (the box still lets %s in)", who)
	}
	if expected != "" && boxDNS != "" && boxDNS != expected {
		line += fmt.Sprintf("; the box's Tailscale name is %s, not %s: the links will not open", boxDNS, expected)
	}
	return line
}
