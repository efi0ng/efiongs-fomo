package ask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
	"github.com/efi0ng/efiongs-fomo/internal/review/result"
	"github.com/efi0ng/efiongs-fomo/internal/s3"
)

// Store is the bucket calls a record's read needs; *s3.Client has them.
type Store interface {
	List(ctx context.Context, prefix string) ([]s3.Object, error)
	Get(ctx context.Context, key string, w io.Writer) (s3.Download, error)
}

// What one record may be: a record far above this is not a review's.
const (
	maxFiles = 2000
	maxBytes = 100 << 20
)

var runIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// bucketFolder is the folder of the bucket the log store keeps its objects in.
const bucketFolder = "ci-logs/"

// Fetch reads the record <config.StoreFolder>/<run id>/ of the log store from the bucket into <recordDir>/<run id>/ and puts its result at
// resultPath, the places a local run uses. The record is written beside its place and moved there whole, and the result
// comes last: a record that cannot be read leaves neither.
func Fetch(ctx context.Context, store Store, runID, recordDir, resultPath string) (result.Result, error) {
	var res result.Result
	if !runIDRe.MatchString(runID) {
		return res, errors.New("the run id is not a plain name")
	}
	dest := filepath.Join(recordDir, runID)
	if _, err := os.Stat(dest); err == nil {
		return res, fmt.Errorf("%s exists already", dest)
	}
	folder := bucketFolder + config.StoreFolder + "/" + runID + "/"
	objects, err := store.List(ctx, folder)
	if err != nil {
		return res, err
	}
	var total int64
	for _, o := range objects {
		total += o.Size
	}
	switch {
	case len(objects) == 0:
		return res, fmt.Errorf("nothing is stored under %s", folder)
	case len(objects) > maxFiles || total > maxBytes:
		return res, fmt.Errorf("the record under %s is bigger than a review's (%d files, %d bytes)", folder, len(objects), total)
	}
	if err := os.MkdirAll(recordDir, 0o755); err != nil {
		return res, err
	}
	tmp, err := os.MkdirTemp(recordDir, ".fetch-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tmp)
	for _, o := range objects {
		if err := download(ctx, store, o, folder, tmp); err != nil {
			return res, err
		}
	}
	data, err := os.ReadFile(filepath.Join(tmp, result.ResultFile))
	if err == nil {
		err = json.Unmarshal(data, &res)
	}
	if err != nil {
		return res, fmt.Errorf("the record's %s cannot be read: %w", result.ResultFile, err)
	}
	if res.RunID != runID {
		return res, errors.New("the record's result names another run")
	}
	if err := os.Rename(tmp, dest); err != nil {
		return res, err
	}
	err = os.MkdirAll(filepath.Dir(resultPath), 0o755)
	if err == nil {
		err = os.WriteFile(resultPath, data, 0o644)
	}
	if err != nil {
		_ = os.RemoveAll(dest)
		return res, err
	}
	return res, nil
}

// download keeps one object of the record under dir, by the name below folder; a name that leaves dir is refused.
func download(ctx context.Context, store Store, o s3.Object, folder, dir string) error {
	rel := strings.TrimPrefix(o.Key, folder)
	if rel == "" || strings.HasSuffix(rel, "/") {
		return nil // a folder's own key
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) || strings.ContainsAny(rel, `\:`) {
		return fmt.Errorf("the record holds a file name that is not plain (%q)", rel)
	}
	target := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	got, err := store.Get(ctx, o.Key, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got.Stored != "" && got.Stored != got.SHA256 {
		return fmt.Errorf("%s does not match its stored hash", o.Key)
	}
	return nil
}
