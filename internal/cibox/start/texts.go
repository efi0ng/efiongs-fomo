package start

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
)

const (
	tailscaleInstall = "https://tailscale.com/install.sh"
	authKeyLife      = 10 * time.Minute
	// ownerRoot is who a file a start puts on the box belongs to until the set-up hands it to its user.
	ownerRoot = "root"
)

// firewallRequest has no inbound rule at all and the outbound open (Tailscale, the git host, the pod providers). It follows the tag, so it covers the
// Droplet from its first second.
func firewallRequest(name string) map[string]any {
	everywhere := map[string]any{"addresses": []string{"0.0.0.0/0", "::/0"}}
	return map[string]any{"name": name, "tags": []string{name}, "inbound_rules": []any{},
		"outbound_rules": []any{
			map[string]any{"protocol": "icmp", "destinations": everywhere},
			map[string]any{"protocol": "tcp", "ports": "all", "destinations": everywhere},
			map[string]any{"protocol": "udp", "ports": "all", "destinations": everywhere},
		}}
}

func dropletRequest(name, region, size, image, userData string) map[string]any {
	return map[string]any{"name": name, "region": region, "size": size, "image": image, "user_data": userData, "tags": []string{name},
		"monitoring": false, "ipv6": false, "backups": false}
}

// userData is the boot script: install Tailscale and join the tailnet with Tailscale SSH on. The key is single-use, ephemeral and expires in
// minutes: the one secret allowed in a boot script, because the box is unreachable until it joins. Every other secret arrives afterwards over ssh.
func userData(authKey, hostname string) string {
	return fmt.Sprintf("#!/bin/bash\nset -e\ncurl -fsSL %s | sh\ntailscale up --authkey=%s --ssh --hostname=%s\n", tailscaleInstall, authKey, hostname)
}

// regionsFor are the regions open for new Droplets that offer the size, sorted.
func regionsFor(sizeRegions []string, available map[string]bool) []string {
	var out []string
	for _, r := range sizeRegions {
		if available[r] {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}

func probeHost(region string) string { return region + ".digitaloceanspaces.com" }

// quotedLine is `name = "value"`, as the log store's config is laid out.
func quotedLine(name, value string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(value)
	return fmt.Sprintf("%s = %s", name, strings.TrimRight(b.String(), "\n"))
}

func quotedList(values ...string) string {
	words := make([]string, len(values))
	for i, v := range values {
		words[i] = strings.TrimPrefix(quotedLine("", v), " = ")
	}
	return "[" + strings.Join(words, ", ") + "]"
}

// log store service's folders and kinds: the Factory's own.
const (
	storeFolderPrefix = "ci-logs"
)

// cistoreConfig is the log store's config: the project's [keys] table, the broker at url and the driver login's path; on the box (serve) also the
// service's login and its tables. Paths and key names only, no value.
func cistoreConfig(box *cibox.Box, keys, url, driver string, serve bool) string {
	text := strings.TrimRight(keys, " \t\r\n") + "\n\n[broker]\n" + quotedLine("url", url) + "\n" + quotedLine("driver_credentials", driver) + "\n"
	if serve {
		text += quotedLine("serve_credentials", box.Pool.Dir+"/serve.json") + "\n"
		text += "\n[serve]\n" + quotedLine("issuer_seed_file", box.IssuerSeed()) + "\n" + quotedLine("token_key_file", path.Join(box.Pool.Dir, "cistore-token.key")) + "\n" +
			quotedLine("folder_prefix", storeFolderPrefix) + "\n" + quotedLine("pod_tag", box.Pool.PodTag) + "\n" +
			quotedLine("client_id", box.Secrets.PodOAuth[0]) + "\n" + quotedLine("client_secret", box.Secrets.PodOAuth[1]) + "\n"
		text += "kinds = " + quotedList("runs", "scheduled") + "\nreport_kinds = " + quotedList("dev") + "\nprogress = true\n"
	}
	return text
}

// keysScript makes the pool's ssh key and the agent's, and prints the agent's public key.
func keysScript(poolDir string) string {
	return fmt.Sprintf(`set -e
cd %s
rm -f ssh_key ssh_key.pub agent_ssh_key agent_ssh_key.pub
ssh-keygen -q -t ed25519 -N '' -C pool -f ssh_key
ssh-keygen -q -t ed25519 -N '' -C agent -f agent_ssh_key
cat agent_ssh_key.pub
`, poolDir)
}

// brokerScript makes the broker's config and every login, once: a second run would make new logins and stop every earlier one.
// A central Droplet's makes each product box's too, and moves them out of the pool's folder, which the daemon's user owns,
// to root's: a product box's start takes them from there.
func brokerScript(box *cibox.Box) string {
	boxes, move := "", ""
	if box.Central != nil {
		for _, p := range box.Central.Products {
			boxes += " --product-box " + remote.Quote(p.Box)
		}
		move = fmt.Sprintf("rm -rf %[2]s\nmkdir -p %[3]s\nmv %[1]s %[2]s\n", path.Join(box.Pool.Dir, brokerconf.BoxDir), cibox.ProductLogins, path.Dir(cibox.ProductLogins))
	}
	return fmt.Sprintf("set -e\ncd %s\n%s broker-config --config %s --out %s%s\n%s", box.Pool.Dir, box.Program("pod-pool"), path.Join(box.Pool.Dir, cibox.PoolConfigName), box.Pool.Dir, boxes, move)
}

// placeCaller hands the job service's caller login to the daemon user and removes the broker's copy.
func placeCaller(box *cibox.Box) string {
	ci := box.Users.Daemon
	return fmt.Sprintf("set -e\ninstall -d -m 700 -o %[1]s -g %[1]s %[2]s %[3]s\ninstall -m 600 -o %[1]s -g %[1]s %[4]s %[5]s\nrm -f %[4]s\n",
		ci, box.Folders.Config, box.CredsDir(), path.Join(box.Pool.Dir, "jobcaller.json"), box.JobCaller())
}

// keepLogin gives the daemon user its own pool login and pod key, copies of the agent's made before they leave the pool's folder.
func keepLogin(box *cibox.Box) string {
	ci, creds := box.Users.Daemon, box.CredsDir()
	return fmt.Sprintf(`set -e
install -d -m 700 -o %[1]s -g %[1]s %[2]s %[3]s
install -m 600 -o %[1]s -g %[1]s %[4]s/agent.json %[3]s/agent.json
install -m 600 -o %[1]s -g %[1]s %[4]s/%[5]s %[3]s/%[5]s
chown %[1]s:%[1]s %[3]s/%[6]s
chmod 600 %[3]s/%[6]s
`, ci, box.Folders.Config, creds, box.Pool.Dir, cibox.AgentKeyName, cibox.PoolConfigName)
}

// cloneScript is the project's clone, made as root on a fresh box before its set-up. The deploy key and the pinned host key are in place already
// (the daemon user's own paths); the set-up gives them their owner. The line `box cloned` is what the start says of it.
const cloneScript = `set -e
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends git openssh-client >/dev/null
export GIT_SSH_COMMAND="$SSH_COMMAND"
mkdir -p "$(dirname "$APP")"
git clone -q --branch "$REF" "$REPO_URL" "$APP"
git -C "$APP" config core.sshCommand "$GIT_SSH_COMMAND"
echo "box cloned: $(git -C "$APP" rev-parse --short HEAD) on $REF"
`

// cloneCommand runs cloneScript, which is sent as input, with its facts as variables.
func cloneCommand(box *cibox.Box, ref, dir string) string {
	return fmt.Sprintf("REF=%s REPO_URL=%s APP=%s SSH_COMMAND=%s bash -s", remote.Quote(ref), remote.Quote(box.Droplet.Repo), remote.Quote(dir), remote.Quote(box.SSHCommand()))
}

// setUpCommand is the one command that sets the box up from the clone: what a start runs and what the provisioning service executes.
func setUpCommand(box *cibox.Box, target string, trial bool) string {
	words := []string{"bash", path.Join(box.Folders.App, box.Services.ProvisionScript), "--target", target}
	if trial {
		words = append(words, "--trial")
	}
	return quoteAll(words)
}

func quoteAll(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = remote.Quote(w)
	}
	return strings.Join(q, " ")
}

// restartProvision is the daemon user's one root command: start the provisioning service.
func restartProvision(box *cibox.Box) string {
	return "/usr/bin/systemctl start " + box.Services.Provision + ".service"
}
