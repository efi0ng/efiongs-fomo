package podssh_test

import (
	"context"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
)

// A target pinned to its ed25519 key must be reached even when its sshd holds an ECDSA key too: Go's client would otherwise be shown the ECDSA one and
// refuse the target as changed (found on the Windows OpenSSH service, which holds three host keys).
func TestAPinnedHostKeyIsReachedOnAServerThatHoldsAnotherKeyType(t *testing.T) {
	private, public := sshtest.NewKey(t)
	server := sshtest.StartWithEcdsaHostKey(t, public)
	client, err := podssh.NewClient(private)
	if err != nil {
		t.Fatal(err)
	}
	target := podssh.Target{Address: server.Address, Port: server.Port, User: "u"}
	if _, err := client.Run(context.Background(), target, server.HostKey, "true", nil); err != nil {
		t.Fatalf("the pinned ed25519 key was not accepted: %v", err)
	}
	shown, err := client.Probe(context.Background(), target)
	if err != nil || shown == server.HostKey {
		t.Fatalf("the server must show another key to a client that does not ask (the test would prove nothing): %v %q", err, shown)
	}
	if _, err := client.Run(context.Background(), target, shown, "true", nil); err != nil {
		t.Fatalf("a key learned by Probe must still be accepted: %v", err)
	}
}

// A caller that wants no output passes none: the target's Windows upload does, and the script's own output (a progress stream on stderr) must not panic the copy.
func TestACommandThatPrintsRunsWhenTheCallerTakesNoOutput(t *testing.T) {
	private, public := sshtest.NewKey(t)
	server := sshtest.Start(t, public)
	server.Reply = func(string) (string, uint32, bool) { return "some output", 0, true }
	client, err := podssh.NewClient(private)
	if err != nil {
		t.Fatal(err)
	}
	code, err := client.Exec(context.Background(), podssh.Target{Address: server.Address, Port: server.Port, User: "u"}, server.HostKey, "anything", nil, nil)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v", code, err)
	}
}
