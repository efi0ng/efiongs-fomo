package start_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
	"github.com/efi0ng/efiongs-fomo/internal/tsauth"
)

// taggedTailscale records the tags keys are made with; its client may give two.
type taggedTailscale struct{ tags *[]string }

func (taggedTailscale) Token(context.Context) (tsauth.Token, error) {
	return tsauth.Token{Access: "access", Tags: []string{"tag:example-factory", "tag:example-product"}}, nil
}

func (f taggedTailscale) NewKeyWith(_ context.Context, _ tsauth.Token, tag, _ string, _ time.Duration) (string, error) {
	*f.tags = append(*f.tags, tag)
	return tsAuthKey, nil
}

// centralWorld is a computer with a box file and no project: not one file of a product's, and no default branch to ask for.
func centralWorld(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.box = boxtest.Central(t)
	w.root, w.originHead = w.box.Root, ""
	w.values["RUNPOD_API_KEY_FOR_POOL"] = poolSecret
	return w
}

// boxCopyIsRootsAlone checks the box's copy of the box file: its text, root's, mode 600, in no folder of the daemon's user.
func boxCopyIsRootsAlone(t *testing.T, w *world) {
	t.Helper()
	if string(w.boxFiles[cibox.BoxCopy]) != boxtest.CentralText || w.boxModes[cibox.BoxCopy] != "600" {
		t.Errorf("the box's copy: mode %q, text %q", w.boxModes[cibox.BoxCopy], w.boxFiles[cibox.BoxCopy])
	}
	for _, folder := range []string{w.box.Folders.Home, w.box.Folders.App, w.box.Folders.Config, w.box.Pool.Dir} {
		if strings.HasPrefix(cibox.BoxCopy, folder+"/") {
			t.Errorf("the box's copy %s is in %s", cibox.BoxCopy, folder)
		}
	}
	for _, c := range w.commands {
		if strings.Contains(c, cibox.BoxCopy) && !strings.Contains(c, "chown root:root") {
			t.Errorf("the box's copy is not root's: %s", c)
		}
	}
}

func TestACentralTrialStartNeedsOnlyItsBoxFile(t *testing.T) {
	w := centralWorld(t)
	var tags []string
	d := w.deps()
	d.Folder, d.Tailscale = w.trialDir, taggedTailscale{&tags}
	if err := w.run(d, start.Options{Name: "factory-trial-t1"}); err != nil {
		t.Fatal(err, w.said())
	}
	boxCopyIsRootsAlone(t, w)
	all := strings.Join(w.commands, "\n")
	if len(w.callsOf("Archive")) != 0 || strings.Contains(all, "git clone") || strings.Contains(all, "REF=") || !strings.Contains(all, "ci-box set-up --trial") {
		t.Errorf("the commands:\n%s", all)
	}
	if strings.Join(tags, ",") != "tag:example-factory" {
		t.Errorf("the key's tags %v", tags)
	}
	if pool := string(w.boxFiles["/etc/pod-pool/pod-pool.toml"]); !strings.Contains(pool, `prefix = "factory-trialpods-t1-"`) {
		t.Errorf("the pool file:\n%s", pool)
	}
	if !strings.Contains(w.said(), "box ready: ssh root@"+boxIP) {
		t.Errorf("said:\n%s", w.said())
	}
}

// A central Droplet's live start gives it the box file in place of a clone, and refuses a branch: there is no product's code to take.
func TestACentralLiveStartClonesNothingAndTakesNoBranch(t *testing.T) {
	w := centralWorld(t)
	if err := w.run(w.deps(), start.Options{Target: "main"}); err != start.ErrRefused || len(w.mutations()) != 0 {
		t.Fatalf("with --target: %v, said %q", err, w.said())
	}
	var tags []string
	d := w.deps()
	d.Tailscale = taggedTailscale{&tags}
	if err := w.run(d, start.Options{}); err != nil {
		t.Fatal(err, w.said())
	}
	boxCopyIsRootsAlone(t, w)
	all := strings.Join(w.commands, "\n")
	if strings.Contains(all, "git clone") || !strings.Contains(all, "systemctl start factory-daemon") || string(w.boxFiles["/srv/factory/.ssh/deploy"]) != deployText {
		t.Errorf("the commands:\n%s", all)
	}
}
