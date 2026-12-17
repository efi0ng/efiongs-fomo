package lease

import (
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// sshReader is an SSH reader against an in-process pod that prints out for any command; the pod's access is returned.
func sshReader(t *testing.T, out string) (Reader, pool.PodAccess) {
	t.Helper()
	private, public := sshtest.NewKey(t)
	server := sshtest.Start(t, public)
	server.Reply = func(string) (string, uint32, bool) { return out + "\n", 0, true }
	reader, err := SSHReader(private, "pod-check reading", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return reader, pool.PodAccess{Address: server.Address, Port: server.Port, User: "runner", HostKey: server.HostKey}
}
