package start

import (
	"context"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

// What a start does differently for a central Droplet: it takes no code of a product. The box is given its box file,
// and the Factory's release sets it up from that: `ci-box provision`, which the box's provisioning service runs too.

// centralOptions are the options with the box file's region, "" for one not given; refusal is why they cannot be a central start's.
func centralOptions(box *cibox.Box, o Options) (Options, string) {
	if o.Ref != "" || o.Target != "" {
		return o, "--ref and --target are for a product's box; a central Droplet runs the Factory's release."
	}
	if o.Region == "" {
		o.Region = box.Central.Droplet.Region
	}
	return o, ""
}

// putBoxFile gives a central Droplet its copy of the box file, root's alone: the only settings its set-up reads.
func (r *run) putBoxFile(ctx context.Context) error {
	return r.put(ctx, cibox.BoxCopy, []byte(r.d.Box.Central.Text), 0o600)
}

// centralScript provisions a box the Factory's release sets up: a central Droplet or a product box. A fresh box has no Factory release, so the launcher the computer's pin names
// is put there first, checked against the pin, and places the release; a trial's own program, when one was sent,
// provisions instead of the release's.
const centralScript = `set -e
app=@APP@
if [ ! -e "$app/.fomo" ]; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq
  apt-get install -y -qq --no-install-recommends git >/dev/null
  mkdir -p "$app/.fomo-bin"
  curl -fsSL -o "$app/.fomo-bin/fomo.new" @URL@
  echo @SUM@"  $app/.fomo-bin/fomo.new" | sha256sum -c - >/dev/null
  chmod 755 "$app/.fomo-bin/fomo.new"
  mv -f "$app/.fomo-bin/fomo.new" "$app/.fomo-bin/fomo"
  HOME=@HOME@ "$app/.fomo-bin/fomo" fomo-agents install "$app"
fi
if [ -x @PROGRAM@ ]; then exec @PROGRAM@ provision@TRIAL@; fi
exec "$app/.fomo-bin/fomo" ci-box provision@TRIAL@
`

// centralSetUp is centralScript with the box's facts: the input of the shell that provisions it over ssh.
func centralSetUp(box *cibox.Box, trial bool, launcherURL, launcherSHA string) string {
	flag := ""
	if trial {
		flag = " --trial"
	}
	return strings.NewReplacer("@APP@", remote.Quote(box.Folders.App), "@HOME@", remote.Quote(box.Folders.Home), "@URL@", remote.Quote(launcherURL),
		"@SUM@", remote.Quote(launcherSHA), "@PROGRAM@", remote.Quote(cibox.TrialProgram), "@TRIAL@", flag).Replace(centralScript)
}
