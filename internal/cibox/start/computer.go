package start

import (
	"context"
	"fmt"
	"path"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// A start brings no broker login and no pods' key to the computer that runs it: a computer signs in with keys of its
// own, which the list beside the box file holds. So a start is refused from a computer the list does not have.

// listedRefusal is why the new box would not know this computer, "" when list holds its keys.
func (r *run) listedRefusal(list computers.List) string {
	own, err := computers.Own(r.d.LiveFolder)
	if err == nil && list.Holds(own) {
		return ""
	}
	return fmt.Sprintf("%s does not list this computer's keys, so it could not reach the new box: run `ci-box computer set-up` here, then `ci-box computer add` with the line it prints", computers.FileName)
}

// keepFiles writes this computer's pool and log store files for the box, which name its own keys in the live folder
// (a trial's files too), and gives the daemon user its own pool login, a copy of the box's.
func (r *run) keepFiles(ctx context.Context, p plan, agentPublic string) error {
	box, folder := r.d.Box, r.d.Folder
	own := func(file string) string { return filepath.ToSlash(filepath.Join(r.d.LiveFolder, file)) }
	local, err := r.fill(p.pool, own(brokerconf.MonitorCred), agentPublic)
	if err != nil {
		return err
	}
	store := cistoreConfig(box, p.keys, r.brokerURL(box.Pool.BrokerPort), own(brokerconf.DriverCred), false)
	for name, text := range map[string]string{cibox.PoolConfigName: local, "cistore.toml": store} {
		if err := privatefile.Write(filepath.Join(folder, name), []byte(text)); err != nil {
			return err
		}
	}
	onBox, err := r.fill(p.pool, box.CredsDir()+"/"+brokerconf.AgentCred, agentPublic)
	if err != nil {
		return err
	}
	if err := r.put(ctx, path.Join(box.CredsDir(), cibox.PoolConfigName), []byte(onBox), 0o600); err != nil {
		return err
	}
	if _, err := r.run(ctx, "give the daemon user its pool login", keepLogin(box), nil, sshLimit); err != nil {
		return err
	}
	_, err = r.run(ctx, "remove the logins from the pool's folder",
		fmt.Sprintf("cd %s && rm -f agent.json monitor.json owner.json agent_ssh_key agent_ssh_key.pub", remote.Quote(box.Pool.Dir)), nil, sshLimit)
	return err
}
