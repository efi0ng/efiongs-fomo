package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/pages"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

const (
	// pagesBudget is the whole pages part's time. It never stops a landing or an update: it says what failed and returns.
	pagesBudget = 120 * time.Second
	// pagesMargin is what the part leaves of the provisioning service's limit.
	pagesMargin = 30 * time.Second
	pullEvery   = 30 // seconds between two pulls
)

// repositoryURL is the pages repository as its client's settings name it.
var repositoryURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9._-]+)/([A-Za-z0-9._-]+?)(?:\.git)?/?$`)

// budget gives each command of the pages part what is left of its time; one past it, or one that fails, is an error.
type budget struct {
	h   Host
	end time.Time
}

func newBudget(h Host, deadline time.Time) budget {
	end := h.Now().Add(pagesBudget)
	if deadline.Before(end) {
		end = deadline
	}
	return budget{h, end}
}

func (b budget) code(argv ...string) (int, string, error) {
	left := b.end.Sub(b.h.Now())
	if left <= 0 {
		return 0, "", fmt.Errorf("over its %d seconds", int(pagesBudget.Seconds()))
	}
	code, out := b.h.RunWithin(argv, left)
	return code, out, nil
}

func (b budget) run(argv ...string) error {
	code, out, err := b.code(argv...)
	if err == nil && code != 0 {
		err = fmt.Errorf("%s failed (%d): %s", strings.Join(argv[:min(len(argv), 3)], " "), code, oneLine(out, 200))
	}
	return err
}

// put writes the file as root when its content differs; true when it did.
func (b budget) put(file, text string, mode fs.FileMode) (bool, error) {
	return writeIfChanged(b.h, file, text, mode)
}

// installPages is the agents' pages, last of the set-up and never failing it: what fails (a hang included) is said in one line, and the box's landing units
// are as they were. Without the pages' read key the box has the user and the folders and nothing else.
func (r *run) installPages(deadline time.Time) {
	if r.box.Pages == nil {
		return
	}
	if err := r.pages(newBudget(r.h, deadline)); err != nil {
		r.h.Say(fmt.Sprintf("provision: pages were not set up (%s); the landing's units are as they were and the next run tries again", oneLine(err.Error(), 250)))
	}
}

func (r *run) pages(b budget) error {
	l, p := r.l, r.box.Pages
	if code, _, err := b.code("id", p.User); err != nil {
		return err
	} else if code != 0 {
		if err := b.run("useradd", "--system", "--home-dir", p.Home, "--shell", "/usr/sbin/nologin", p.User); err != nil {
			return err
		}
	}
	for _, d := range []struct{ path, mode string }{{p.Home, "0700"}, {path.Join(p.Home, sshDirName), "0700"}, {p.Root, "0750"}} {
		if err := b.run("install", "-d", "-o", p.User, "-g", p.User, "-m", d.mode, d.path); err != nil {
			return err
		}
	}
	if _, found, err := read(r.h, p.Key()); err != nil {
		return err
	} else if !found { // no read key: pages are off, and `status` says so; the user and the folders let a later push send one
		return r.stopPages(b)
	}
	if _, err := b.put(l.pagesKnownHosts(), r.box.Droplet.HostKey+"\n", 0o644); err != nil {
		return err
	}
	for _, f := range []struct{ path, mode string }{{p.Key(), "0600"}, {l.pagesKnownHosts(), "0644"}} {
		if err := b.run("chown", p.User+":"+p.User, f.path); err != nil {
			return err
		}
		if err := b.run("chmod", f.mode, f.path); err != nil {
			return err
		}
	}
	// The reader goes first: a failed Caddy download must not leave a removed reader let in by the running config.
	changed, err := b.put(p.Caddyfile(), l.caddyfile(r.reader()), 0o644)
	if err != nil {
		return err
	}
	if _, running, err := read(r.h, l.unit(p.Service)); err != nil {
		return err
	} else if changed && running {
		if err := b.run("systemctl", "restart", p.Service+".service"); err != nil {
			return err
		}
	}
	caddy, err := r.installCaddy(b)
	if err != nil {
		return err
	}
	if _, err := b.put(l.pagesListing(), listingHTML, 0o644); err != nil {
		return err
	}
	if err := b.run(caddy, "validate", "--config", p.Caddyfile(), "--adapter", "caddyfile"); err != nil {
		return err
	}
	remote, err := r.pagesRemote()
	if err != nil {
		return err
	}
	for _, u := range []unitFile{{l.unit(p.Service), l.pagesServiceUnit(caddy)}, {l.unit(p.PullService), l.pagesPullUnit(remote)}, {l.pagesTimerPath(), l.pagesPullTimer()}} {
		if _, err := b.put(u.path, u.text, 0o644); err != nil {
			return err
		}
	}
	for _, argv := range [][]string{
		{"systemctl", "daemon-reload"}, // every time: a reload that failed after the units were written is redone by the next run
		{"systemctl", "enable", p.Service + ".service", p.PullService + ".timer"},
		{"systemctl", "restart", p.Service + ".service"}, // every time: a restart that failed after the file was written is applied by the next run
		{"systemctl", "start", p.PullService + ".timer"},
		{"tailscale", "serve", "--bg", "--https=443", "unix:" + p.Socket()},
	} {
		if err := b.run(argv...); err != nil {
			return err
		}
	}
	return nil
}

// reader is the login the pages answer, from the box's settings file: "" when it is not set. The Caddyfile refuses everyone for one that is not a login.
func (r *run) reader() string { return r.boxSetting(r.box.Pages.ReaderSetting) }

// boxSetting is one key of the box's settings file: "" when the key is not named, the file is unreadable or the key is not there.
func (r *run) boxSetting(key string) string {
	if key == "" {
		return ""
	}
	text, _, err := read(r.h, r.box.SettingsFile())
	if err != nil {
		return ""
	}
	values, err := secretfile.Parse(string(text), r.box.SettingsFile())
	if err != nil {
		return ""
	}
	return values[key]
}

// installCaddy puts the pinned Caddy in its versioned folder, checked against the release's SHA-512 before anything is written; one already there is
// left only when it has the pinned program's digest, and is never run before: another program in its place is replaced.
func (r *run) installCaddy(b budget) (string, error) {
	caddy := r.l.caddyPath(r.opt.Caddy.Version)
	if old, found, err := read(r.h, caddy); err != nil || (found && sum(old) == r.opt.Caddy.ProgramSHA256) {
		return caddy, err
	}
	archive, err := r.fetch.Caddy()
	if err != nil {
		return "", fmt.Errorf("the caddy download failed: %w", err)
	}
	program, err := r.opt.Caddy.Program(archive)
	if err != nil {
		return "", err
	}
	return caddy, r.h.Write(caddy, program, Spec{Mode: programMode})
}

// pagesRemote is the pages repository's ssh address: the repository of the pages client's settings in the release (the project's own file, the one its
// links come from), else the box's setting that [pages] repository_setting names. It reads the release's file itself, not through pages.Load: the box runs
// as root with no owner machine folder to look a value up in. An error names the file and the key's name, never a value.
func (r *run) pagesRemote() (string, error) {
	file := path.Join(r.box.Folders.App, pages.SettingsName)
	text, found, err := read(r.h, file)
	if err != nil {
		return "", fmt.Errorf("the pages client's settings %s cannot be read: %w", pages.SettingsName, err)
	}
	var s struct {
		Repository string `toml:"repository"`
	}
	if found {
		if _, err := toml.Decode(string(text), &s); err != nil {
			return "", fmt.Errorf("%s cannot be read", pages.SettingsName)
		}
	}
	repository := s.Repository
	if repository == "" {
		repository = r.boxSetting(r.box.Pages.RepositorySetting)
	}
	if repository == "" {
		return "", fmt.Errorf("the pages repository is in neither %s (its repository) nor the box's setting %q", pages.SettingsName, r.box.Pages.RepositorySetting)
	}
	m := repositoryURL.FindStringSubmatch(repository)
	if m == nil {
		return "", fmt.Errorf("no github.com repository in %s or the box's setting %q", pages.SettingsName, r.box.Pages.RepositorySetting)
	}
	return "git@github.com:" + m[1] + "/" + m[2] + ".git", nil
}

// stopPages is for pages that were set up and lost their key: the config refuses everyone, the route is withdrawn and the units stop and stay off, so a
// reader of the earlier set-up gets nothing. Each part runs whatever an earlier one did; what failed is returned at the end. A box that never had them is
// left as it is.
func (r *run) stopPages(b budget) error {
	l, p := r.l, r.box.Pages
	if _, had, err := read(r.h, l.unit(p.Service)); err != nil || !had {
		return err
	}
	parts := []struct {
		name string
		do   func() error
	}{
		{"the refusing config", func() error {
			if _, found, err := read(r.h, p.Caddyfile()); err != nil || !found {
				return err
			}
			_, err := b.put(p.Caddyfile(), l.caddyfile(""), 0o644)
			return err
		}},
		{"withdrawing the tailscale serve route", func() error {
			if serves, err := r.servesPages(b); err != nil || !serves {
				return err
			}
			return b.run("tailscale", "serve", "--https=443", "off")
		}},
		{"disabling the units", func() error {
			return b.run("systemctl", "disable", "--now", p.Service+".service", p.PullService+".timer")
		}},
		{"stopping the pull", func() error { return b.run("systemctl", "stop", p.PullService+".service") }},
	}
	var failed []string
	for _, part := range parts {
		if err := part.do(); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%s)", part.name, oneLine(err.Error(), 120)))
		}
	}
	if len(failed) > 0 {
		return errors.New("the pages could not be stopped, not done: " + strings.Join(failed, "; "))
	}
	return nil
}

// servesPages is whether `tailscale serve` has the pages' socket behind its 443 route (any other route there is not ours to withdraw).
func (r *run) servesPages(b budget) (bool, error) {
	code, out, err := b.code("tailscale", "serve", "status", "--json")
	if err != nil || code != 0 {
		return false, err
	}
	var status struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if json.Unmarshal([]byte(out), &status) != nil {
		return false, nil
	}
	for host, site := range status.Web {
		for _, h := range site.Handlers {
			if strings.HasSuffix(host, ":443") && h.Proxy == "unix:"+r.box.Pages.Socket() {
				return true, nil
			}
		}
	}
	return false, nil
}
