package landing

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// JobStore is Store on a box with no bucket key (a product box): each object is reached with the job token of the run
// whose folder, <kind>/<run id>/, holds it, and nothing outside such a folder is reached. A wait is the driver login's,
// as on any box.
type JobStore struct {
	Cistore
	Dir string // where each run's token is kept until the job ends; the job and its pod command share it
}

// Token writes the run's token at out. The broker gives one token for a run, so it is asked for once and kept.
func (s JobStore) Token(ctx context.Context, kind, job, out string) error {
	file, err := s.token(ctx, kind, job)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o600)
}

func (s JobStore) token(ctx context.Context, kind, job string) (string, error) {
	file := filepath.Join(s.Dir, kind+"-"+job+".json")
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		return file, err
	}
	return file, s.Cistore.Token(ctx, kind, job, file)
}

// with is cistore's command on the object or folder key, under the run's token.
func (s JobStore) with(ctx context.Context, limit time.Duration, command, key string, more ...string) (Result, error) {
	parts := strings.SplitN(key, "/", 3)
	if len(parts) < 2 || (parts[0] != "runs" && parts[0] != "scheduled") || !jobID.MatchString(parts[1]) {
		return Result{}, fmt.Errorf("cistore %s: %s is in no run's own folder, which is all this box reaches", command, key)
	}
	file, err := s.token(ctx, parts[0], parts[1])
	if err != nil {
		return Result{}, err
	}
	args := append([]string{command, bucketPrefix + "/" + key}, more...)
	return s.call(ctx, limit, append(args, "--token-file", file)...)
}

func (s JobStore) Fetch(ctx context.Context, key, out, sha string) error {
	_, err := s.with(ctx, callLimit, "get", key, out, "--sha256", sha)
	return err
}

func (s JobStore) List(ctx context.Context, prefix string) ([]Object, error) {
	done, err := s.with(ctx, callLimit, "list", prefix)
	if err != nil {
		return nil, err
	}
	var found []Object
	for _, line := range strings.Split(done.Stdout, "\n") {
		name, size, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if name != "" {
			n, _ := strconv.Atoi(size)
			found = append(found, Object{Key: strings.TrimPrefix(name, bucketPrefix+"/"), Size: n})
		}
	}
	return found, nil
}

func (s JobStore) Get(ctx context.Context, key string) (string, bool, error) {
	done, err := s.with(ctx, callLimit, "get", key)
	if err != nil {
		if done.Code == 1 && strings.Contains(done.Stderr, "not found") {
			return "", false, nil
		}
		return "", false, err
	}
	return done.Stdout, true, nil
}

func (s JobStore) PutDir(ctx context.Context, prefix, folder string) error {
	_, err := s.with(ctx, syncLimit, "put-dir", strings.Trim(prefix, "/"), folder)
	return err
}
