package landing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// PodMain is `landing pod SPEC`: the lease's command, run by the lease with the pod it holds in its environment
// (POD_ADDRESS, POD_PORT, POD_USER, POD_NAME, POD_PROVIDER, POD_CARD, POD_HOST_KEY and POD_KEY_FILE, the key's path:
// never the key). It exits 0 once the steps have run to their end, 1 when they could not.
func PodMain(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: landing pod SPEC.json")
		return 2
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "landing pod: "+format+"\n", a...)
		return 1
	}
	var spec Spec
	data, err := os.ReadFile(args[0])
	if err == nil {
		err = json.Unmarshal(data, &spec)
	}
	if err != nil {
		return fail("the spec cannot be read: %v", err)
	}
	port, err := strconv.Atoi(getenv("POD_PORT"))
	if err != nil || getenv("POD_ADDRESS") == "" {
		return fail("the lease gave no pod (POD_ADDRESS, POD_PORT)")
	}
	key, err := os.ReadFile(getenv("POD_KEY_FILE"))
	if err != nil {
		return fail("the pod's key cannot be read: %v", err)
	}
	client, err := podssh.NewClient(key)
	if err != nil {
		return fail("%v", err)
	}
	client.Timeout = 2 * time.Minute
	pod := podssh.Pod{Client: client, Target: podssh.Target{Address: getenv("POD_ADDRESS"), Port: port, User: getenv("POD_USER")}, HostKey: getenv("POD_HOST_KEY")}
	stage := NoStage
	if spec.StageFile != "" {
		stage = NewStageWriter(spec.StageFile, time.Now)
	}
	d := PodDeps{Sleep: Sleep, Stage: stage,
		Store: Cistore{Program: spec.Cistore.Program, Config: spec.Cistore.Config, Secrets: spec.Cistore.Secrets, Run: ExecRunner},
		Say:   func(line string) { fmt.Fprintln(stdout, line) }}
	if err := d.RunPod(ctx, spec, pod, getenv("POD_PROVIDER"), getenv("POD_CARD")); err != nil {
		return fail("%v", err)
	}
	return 0
}
