package landing

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Object is a stored object under a prefix, its key below ci-logs/.
type Object struct {
	Key  string
	Size int
}

// Store is ci-logs in the project's bucket, as far as a run reads and writes it. Keys are below ci-logs/. Every failure
// is an error in words.
type Store interface {
	// Token writes the job's token file (mode 0600) at out.
	Token(ctx context.Context, kind, job, out string) error
	// Written is the sha-256 of the written event of key (the job's own upload, announced through the broker) when it
	// comes within seconds, "" otherwise: also when the object is there with only its stored header, which anyone
	// holding the bucket key can rewrite and so proves nothing.
	Written(ctx context.Context, key string, seconds int) (string, error)
	// Fetch writes the object at key to out, only when its content has that sha-256.
	Fetch(ctx context.Context, key, out, sha string) error
	List(ctx context.Context, prefix string) ([]Object, error)
	// Get is the object's text; ok is false when there is none.
	Get(ctx context.Context, key string) (text string, ok bool, err error)
	// PutDir stores the files under folder as <prefix>/<name>.
	PutDir(ctx context.Context, prefix, folder string) error
}

const (
	bucketPrefix = "ci-logs"
	callLimit    = time.Minute
	syncLimit    = 10 * time.Minute
	waitMargin   = 30 // seconds a wait is given beyond its own limit
	tokenLimit   = 10 // cistore's own limit for a token request
)

// Cistore is Store through the project's cistore program. The secrets files are named to it by path, so no value is ever
// on a command line or in this process.
type Cistore struct {
	Program string
	Config  string
	Secrets []string
	Run     Runner
}

func (c Cistore) call(ctx context.Context, limit time.Duration, args ...string) (Result, error) {
	argv := append([]string{c.Program}, args...)
	argv = append(argv, "--config", c.Config)
	for _, s := range c.Secrets {
		argv = append(argv, "--secrets-file", s)
	}
	done := c.Run(ctx, Command{Argv: argv, Timeout: limit})
	if done.Err != nil {
		return done, fmt.Errorf("cistore %s: %w", args[0], done.Err)
	}
	if done.Code != 0 {
		return done, fmt.Errorf("cistore %s failed (exit %d)", args[0], done.Code)
	}
	return done, nil
}

func (c Cistore) Token(ctx context.Context, kind, job, out string) error {
	done := c.Run(ctx, Command{Argv: []string{c.Program, "token", "--kind", kind, "--job", job, "--out", out, "--config", c.Config},
		Timeout: (tokenLimit + 5) * time.Second})
	switch {
	case done.Err != nil:
		return fmt.Errorf("cistore token did not run (%v)", done.Err)
	case done.Code != 0:
		return fmt.Errorf("cistore token failed (exit %d)", done.Code)
	}
	return nil
}

func (c Cistore) Written(ctx context.Context, key string, seconds int) (string, error) {
	done, err := c.call(ctx, time.Duration(seconds+waitMargin)*time.Second, "wait", bucketPrefix+"/"+key, "--timeout", strconv.Itoa(seconds))
	if err != nil && done.Code != 1 { // 1: not within the time
		return "", err
	}
	kind, sha, _ := strings.Cut(strings.TrimSpace(done.Stdout), " ")
	if done.Code == 0 && kind == "event" && sha != "-" && sha != "" {
		return sha, nil
	}
	return "", nil
}

func (c Cistore) Fetch(ctx context.Context, key, out, sha string) error {
	_, err := c.call(ctx, callLimit, "get", bucketPrefix+"/"+key, out, "--sha256", sha)
	return err
}

func (c Cistore) List(ctx context.Context, prefix string) ([]Object, error) {
	done, err := c.call(ctx, callLimit, "list", bucketPrefix+"/"+prefix)
	if err != nil {
		return nil, err
	}
	var found []Object
	for _, line := range strings.Split(done.Stdout, "\n") {
		name, size, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if name == "" {
			continue
		}
		n, _ := strconv.Atoi(size)
		found = append(found, Object{Key: strings.TrimPrefix(name, bucketPrefix+"/"), Size: n})
	}
	return found, nil
}

func (c Cistore) Get(ctx context.Context, key string) (string, bool, error) {
	done, err := c.call(ctx, callLimit, "get", bucketPrefix+"/"+key)
	if err != nil {
		if done.Code == 1 && strings.Contains(done.Stderr, "not found") {
			return "", false, nil
		}
		return "", false, err
	}
	return done.Stdout, true, nil
}

func (c Cistore) PutDir(ctx context.Context, prefix, folder string) error {
	_, err := c.call(ctx, syncLimit, "put-dir", bucketPrefix+"/"+strings.Trim(prefix, "/")+"/", folder)
	return err
}

// Put stores text as key (a file for cistore to send, removed after).
func (c Cistore) Put(ctx context.Context, key, text string) error {
	_, err := c.put(ctx, key, text, false)
	return err
}

// PutIfAbsent stores text as key only when the key holds nothing; made is false when it was there.
func (c Cistore) PutIfAbsent(ctx context.Context, key, text string) (made bool, err error) {
	return c.put(ctx, key, text, true)
}

func (c Cistore) put(ctx context.Context, key, text string, ifAbsent bool) (bool, error) {
	dir, err := os.MkdirTemp("", "cistore-put-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "object")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		return false, err
	}
	args := []string{"put", bucketPrefix + "/" + key, file}
	if ifAbsent {
		args = append(args, "--if-absent")
	}
	done, err := c.call(ctx, callLimit, args...)
	return err == nil && !strings.HasPrefix(done.Stdout, "exists "), err
}

// Sync downloads what is missing or changed under prefix into folder, only the names (below prefix) that match one of
// the comma-separated globs in only; "" takes them all.
func (c Cistore) Sync(ctx context.Context, prefix, folder, only string) error {
	args := []string{"sync", bucketPrefix + "/" + strings.Trim(prefix, "/"), folder}
	if only != "" {
		args = append(args, "--only", only)
	}
	_, err := c.call(ctx, syncLimit, args...)
	return err
}
