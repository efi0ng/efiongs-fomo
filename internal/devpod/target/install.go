package target

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

const (
	maxArchive   = 256 << 20
	downloadWait = 5 * time.Minute
	npmWait      = 10 * time.Minute
)

// Install puts what is due on the target, saying one line for each. Every download is fetched and checked before the first
// byte is uploaded, so a wrong checksum leaves the target as it was; nothing is run on the target that was not checked. A tool
// already at its pin is not in due, so it is not downloaded.
func Install(ctx context.Context, q InstallRequest, due Due, say func(string)) error {
	tools, err := q.tools()
	if err != nil {
		return err
	}
	l := layout{q.Remote, tools}
	fetched := make([][]byte, len(due.Items))
	for i, it := range due.Items {
		if fetched[i], err = q.fetch(ctx, due.Platform, it); err != nil {
			return fmt.Errorf("%s: %w", it.Name, err)
		}
	}
	for i, it := range due.Items {
		if err := q.place(ctx, l, it, fetched[i]); err != nil {
			return fmt.Errorf("%s could not be installed (%v)", it.Name, err)
		}
		say(fmt.Sprintf("installed %s %s", it.Name, it.Want))
	}
	return nil
}

// fetch is the bytes of an item as the caller's side has checked them: a pinned archive against its sha256 in the pin file, a
// release's program against its manifest, a --pod-tools build as it is. An npm package has none.
func (q InstallRequest) fetch(ctx context.Context, platform string, it Item) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadWait)
	defer cancel()
	switch {
	case it.local != nil:
		return it.local, nil
	case it.release != nil:
		return it.release.Fetch(ctx)
	case it.pin != nil:
		d, ok := it.pin.Download(platform)
		if !ok {
			return nil, nil
		}
		return q.pinned(ctx, d)
	}
	return nil, nil
}

func (q InstallRequest) pinned(ctx context.Context, d pins.Download) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := q.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not download %s: %w", d.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not download %s: %s", d.URL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive))
	if err != nil {
		return nil, fmt.Errorf("could not download %s: %w", d.URL, err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != d.SHA256 {
		return nil, fmt.Errorf("refused %s: its sha256 is %s, the pin file says %s", d.URL, got, d.SHA256)
	}
	return data, nil
}

// place puts one checked item on the target.
func (q InstallRequest) place(ctx context.Context, l layout, it Item, data []byte) error {
	r := l.r
	switch {
	case it.text != "":
		return r.Upload(ctx, r.Join(needsYouFile), []byte(it.text))
	case it.pin == nil: // a Factory program: uploaded beside, then moved over the old one
		return l.putFile(ctx, it.Name, l.bin(l.exe(it.Name)), "", data)
	case it.pin.Npm != "":
		return l.npmInstall(ctx, *it.pin)
	}
	d, _ := it.pin.Download(pinsPlatform(l))
	incoming := l.incoming(it.Name, d.URL)
	switch {
	case it.pin.Into != "":
		if err := r.Upload(ctx, incoming, data); err != nil {
			return err
		}
		return l.run(ctx, l.unpackInto(incoming, l.dir(it.pin.Into)))
	case strings.HasSuffix(d.URL, ".tar.gz"), strings.HasSuffix(d.URL, ".zip"):
		return l.putFile(ctx, it.Name, l.bin(l.exe(it.pin.Program)), d.URL, data)
	}
	return l.putFile(ctx, it.Name, l.bin(l.exe(it.pin.Program)), "", data)
}

func pinsPlatform(l layout) string {
	if l.win() {
		return pins.WindowsAMD64
	}
	return pins.LinuxAMD64
}

// putFile uploads data to the incoming folder and puts the program in its place: an archive's program is looked for by its name,
// a download that is the program itself is moved as it is. The old file is replaced by a move, so it is never half written.
func (l layout) putFile(ctx context.Context, name, dest, archiveURL string, data []byte) error {
	incoming := l.incoming(name, archiveURL)
	if err := l.r.Upload(ctx, incoming, data); err != nil {
		return err
	}
	return l.run(ctx, l.moveInto(incoming, dest, archiveURL != ""))
}

func (l layout) run(ctx context.Context, script string) error {
	_, err := l.r.Run(ctx, script, nil)
	return err
}

// unpackInto is the script that unpacks a runtime's archive, its first folder stripped, into dest, replacing what was there.
func (l layout) unpackInto(archive, dest string) string {
	fresh := l.dir(".new")
	if l.win() {
		return strings.Join([]string{
			"$fresh = " + psQuote(fresh), "$dest = " + psQuote(dest), "$a = " + psQuote(archive),
			"Remove-Item -LiteralPath $fresh -Recurse -Force -ErrorAction SilentlyContinue",
			"Expand-Archive -LiteralPath $a -DestinationPath $fresh -Force",
			"$inner = @(Get-ChildItem -LiteralPath $fresh -Directory)[0]",
			"if (Test-Path -LiteralPath $dest) { Remove-Item -LiteralPath $dest -Recurse -Force }",
			"Move-Item -LiteralPath $inner.FullName -Destination $dest",
			"Remove-Item -LiteralPath $fresh -Recurse -Force",
			"Remove-Item -LiteralPath $a -Force",
		}, "\n")
	}
	f, d, a := podssh.Quote(fresh), podssh.Quote(dest), podssh.Quote(archive)
	return "set -e\nrm -rf " + f + " && mkdir -p " + f + "\ntar -xzf " + a + " -C " + f + " --strip-components=1\nrm -rf " + d + " && mv " + f + " " + d + "\nrm -f " + a
}

// moveInto is the script that puts the incoming file at dest: the program of that name found in the archive, or the file itself.
func (l layout) moveInto(incoming, dest string, archive bool) string {
	name := path.Base(strings.ReplaceAll(dest, `\`, "/"))
	fresh := l.dir(".new")
	if l.win() {
		lines := []string{"$a = " + psQuote(incoming), "$dest = " + psQuote(dest), "New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null"}
		if archive {
			lines = append(lines, "$fresh = "+psQuote(fresh), "Remove-Item -LiteralPath $fresh -Recurse -Force -ErrorAction SilentlyContinue",
				"Expand-Archive -LiteralPath $a -DestinationPath $fresh -Force",
				"$found = Get-ChildItem -LiteralPath $fresh -Recurse -File -Filter "+psQuote(name)+" | Select-Object -First 1",
				"if (-not $found) { throw "+psQuote(name+" is not in the archive")+" }",
				"Move-Item -LiteralPath $found.FullName -Destination $dest -Force",
				"Remove-Item -LiteralPath $fresh -Recurse -Force", "Remove-Item -LiteralPath $a -Force")
		} else {
			lines = append(lines, "Move-Item -LiteralPath $a -Destination $dest -Force")
		}
		return strings.Join(lines, "\n")
	}
	a, d := podssh.Quote(incoming), podssh.Quote(dest)
	lines := []string{"set -e", "mkdir -p " + podssh.Quote(path.Dir(dest))}
	if archive {
		f := podssh.Quote(fresh)
		lines = append(lines, "rm -rf "+f+" && mkdir -p "+f, "tar -xzf "+a+" -C "+f,
			"found=$(find "+f+" -type f -name "+podssh.Quote(name)+" | head -n 1)",
			`[ -n "$found" ] || { echo `+podssh.Quote(name+" is not in the archive")+" >&2; exit 1; }",
			`chmod 755 "$found" && mv -f "$found" `+d, "rm -rf "+f, "rm -f "+a)
	} else {
		lines = append(lines, "chmod 755 "+a, "mv -f "+a+" "+d)
	}
	return strings.Join(lines, "\n")
}

// npmInstall installs a package at its exact version into npm's prefix under tools, with the pinned Node first on the path.
func (l layout) npmInstall(ctx context.Context, t pins.Tool) error {
	ctx, cancel := context.WithTimeout(ctx, npmWait)
	defer cancel()
	spec, prefix := t.Npm+"@"+t.Version, l.dir(npmName)
	flags := "--no-audit --no-fund --loglevel=error"
	if l.win() {
		return l.run(ctx, strings.Join([]string{l.pathWith(l.nodeDir()),
			"& " + psQuote(l.nodeDir()+`\npm.cmd`) + " install --global --prefix " + psQuote(prefix) + " " + psQuote(spec) + " " + flags,
			"if ($LASTEXITCODE -ne 0) { throw \"npm exited $LASTEXITCODE\" }"}, "\n"))
	}
	return l.run(ctx, strings.Join([]string{"set -e", l.pathWith(l.nodeDir() + "/bin"),
		"npm install --global --prefix " + podssh.Quote(prefix) + " " + podssh.Quote(spec) + " " + flags}, "\n"))
}
