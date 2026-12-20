package setup

import (
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"path"
	"strings"
)

// contentSecurityPolicy lets a page have no connections, forms or frames: scripts and styles inline (a mockup may be interactive), images only as data:. The
// sandbox gives the page an opaque origin, so one page cannot read another or this server.
const contentSecurityPolicy = "sandbox allow-scripts allow-popups; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; form-action 'none'"

// listingHTML is a folder's list.
const listingHTML = `<!doctype html>
<meta charset="utf-8">
<title>{{.Path}}</title>
<pre>{{range .Items}}<a href="{{.URL}}">{{.Name}}</a>
{{end}}</pre>
`

func (l layout) pagesListing() string { return path.Join(l.Pages.ConfigDir, "listing.html") }
func (l layout) pagesKnownHosts() string {
	return path.Join(l.Pages.Home, sshDirName, knownHostsName)
}
func (l layout) pagesTimerPath() string {
	return path.Join("/etc/systemd/system", l.Pages.PullService+".timer")
}

// caddyfile is the one site, on the socket only (no TCP listener: only the tailnet's own daemon reaches it, so no other account on the box can forge the
// login header the way it could on a loopback port). With no reader every request is a 403. A page is its file's name; .md is plain text; a folder is a
// list, newest first; the repository's .git is never there. `route` keeps the directives in the order written.
func (l layout) caddyfile(reader string) string {
	guarded := "\trespond 403"
	if cibox.ValidReader(reader) {
		guarded = strings.Join([]string{
			`	@reader header Tailscale-User-Login "` + reader + `"`,
			`	handle @reader {`,
			`		root * ` + l.Pages.Root,
			`		route {`,
			`			@git path */.git */.git/*`,
			`			header {`,
			`				Content-Security-Policy "` + contentSecurityPolicy + `"`,
			`				X-Content-Type-Options nosniff`,
			`				Cache-Control no-cache`,
			`			}`,
			`			respond @git 404`,
			`			@folder {`,
			`				path */`,
			`				not query sort=*`,
			`			}`,
			`			redir @folder {path}?sort=time&order=desc 302`,
			`			@markdown path *.md`,
			`			header @markdown Content-Type "text/plain; charset=utf-8"`,
			`			file_server {`,
			`				browse ` + l.pagesListing(),
			`				hide .git`,
			`				index off`,
			`			}`,
			`		}`,
			`	}`,
			`	respond 403`,
		}, "\n")
	}
	return "{\n\tadmin off\n\tauto_https off\n}\n\nhttp:// {\n\tbind unix/" + l.Pages.Socket() + "|0600\n" + guarded + "\n}\n"
}

func (l layout) pagesServiceUnit(caddy string) string {
	p := l.Pages
	return "[Unit]\n" + l.nameLine("pages (Caddy on a socket)") + "After=network.target\n\n[Service]\nUser=" + p.User + "\nGroup=" + p.User + "\nEnvironment=HOME=" + p.Home +
		"\nRuntimeDirectory=" + path.Base(p.SocketDir) + "\nRuntimeDirectoryMode=0700\nExecStart=" + caddy + " run --config " + p.Caddyfile() +
		" --adapter caddyfile\nRestart=on-failure\nRestartSec=10\nNoNewPrivileges=true\n\n[Install]\nWantedBy=multi-user.target\n"
}

// pagesPullUnit is one pull, as the pages user with its read-only key: fetch the configured repository, follow its default branch (it may change), set the
// copy to its head. A failed fetch ends before the reset, so the last copy stays; the time limit keeps a hung ssh from outliving the timer's period.
// No clone and no delete: a repository change is a new origin fetched over the old copy. core.symlinks=false checks a committed link out as a plain file,
// so no link can reach a file outside the page root.
func (l layout) pagesPullUnit(remote string) string {
	p := l.Pages
	ssh := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes -o UserKnownHostsFile=%s -o BatchMode=yes -o ConnectTimeout=10", p.Key(), l.pagesKnownHosts())
	script := "[ -d .git ] || git init --quiet; git config core.symlinks false; git remote set-url origin " + remote + " 2>/dev/null || git remote add origin " + remote +
		"; git fetch --quiet origin && git remote set-head origin --auto >/dev/null && git reset --hard --quiet origin/HEAD && git clean -fdxq"
	return "[Unit]\n" + l.nameLine("pages pull") + "After=network-online.target\n\n[Service]\nType=oneshot\nUser=" + p.User + "\nGroup=" + p.User + "\nWorkingDirectory=" + p.Root +
		"\nEnvironment=HOME=" + p.Home + "\nEnvironment=\"GIT_SSH_COMMAND=" + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(ssh) + "\"\n" +
		fmt.Sprintf("TimeoutStartSec=%d\n", pullEvery-5) + "ExecStart=/bin/sh -c '" + script + "'\n"
}

func (l layout) pagesPullTimer() string {
	return "[Unit]\n" + l.nameLine(fmt.Sprintf("pages pull, every %d seconds", pullEvery)) +
		fmt.Sprintf("\n[Timer]\nOnActiveSec=5s\nOnUnitInactiveSec=%ds\nAccuracySec=1s\n\n[Install]\nWantedBy=timers.target\n", pullEvery)
}
