package run_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/publish"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// Claim: a config with no record_ref gets the local publisher (no git), and a run with it leaves its record in
// record_dir/<run id>/, the layout a push puts under <record_folder>/<run id>/, with nothing pushed.
func TestNoRecordRefKeepsTheRecordInALocalFolder(t *testing.T) {
	dir := t.TempDir()
	r := newRig(t)
	cfg := &r.job.Config
	cfg.Git.RecordRef, cfg.Git.RecordFolder, cfg.RecordDir = "", "", dir
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a config with record_dir and no record_ref is refused: %v", err)
	}
	pub := publish.For(*cfg, deploySent)
	if _, local := pub.(publish.Local); !local {
		t.Fatalf("publisher is %T, want the local one: a git publisher would push", pub)
	}
	deps := r.deps()
	deps.Publisher = pub
	code := run.Run(t.Context(), deps, r.job)
	res := r.result()
	if code != run.ExitRan || !res.Published || res.Record != filepath.ToSlash(dir)+"/"+res.RunID {
		t.Fatalf("exit %d, published %v (%s), record %q", code, res.Published, res.PublishNote, res.Record)
	}
	for _, name := range []string{"result.json", "harness.txt"} {
		if data, err := os.ReadFile(filepath.Join(dir, res.RunID, name)); err != nil || len(data) == 0 {
			t.Errorf("%s is not in the local record: %v", name, err)
		}
	}
}

func second(_ int, err error) error { return err }

// Claim: the pod's record is packed by the repository's own commands: a name in it that leaves the record's folder is left
// out, so it writes nowhere else on this machine, and the rest of the record is kept.
func TestANameInThePodsRecordThatLeavesItsFolderIsLeftOut(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "records")
	r := newRig(t)
	cfg := &r.job.Config
	cfg.Git.RecordRef, cfg.Git.RecordFolder, cfg.RecordDir = "", "", dir
	var packed bytes.Buffer // the names as given: tarOf would put "./" before an absolute one
	w := tar.NewWriter(&packed)
	for _, name := range []string{"./harness.txt", "./tests/go/a_test.go", "../../escaped", "./tests/../../../climbed", "/rooted", `..\..\backslashed`, "C:drive"} {
		if err := errors.Join(w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}), second(w.Write([]byte("x")))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r.pod.rawTar = packed.Bytes()
	deps := r.deps()
	deps.Publisher = publish.For(*cfg, deploySent)
	code := run.Run(t.Context(), deps, r.job)
	res := r.result()
	if code != run.ExitRan || !res.Published {
		t.Fatalf("exit %d, published %v (%s)", code, res.Published, res.PublishNote)
	}
	var written []string
	if err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(filepath.Join(dir, res.RunID), path)
			written = append(written, filepath.ToSlash(rel))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"harness.txt", "result.json", "tests/go/a_test.go"}; !slices.Equal(written, want) {
		t.Errorf("written %q, want %q", written, want)
	}
	if !strings.Contains(r.output(), "were left out") {
		t.Errorf("nothing says names were left out: %s", r.output())
	}
}
