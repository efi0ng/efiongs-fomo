package progresslog

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/s3"
)

// Bucket is the few calls on the log's bucket that this package makes; *s3.Client is one.
type Bucket interface {
	Head(ctx context.Context, key string) (s3.Object, error)
	PutIfAbsent(ctx context.Context, key string, body io.Reader, size int64, sha, md5 string) (bool, error)
	List(ctx context.Context, prefix string) ([]s3.Object, error)
	Get(ctx context.Context, key string, w io.Writer) (s3.Download, error)
	Presign(method, key string, ttl time.Duration, signed map[string]string) string
}

// Store is the log in a bucket: Folder is the bucket's folder that holds the logs ("" for none), the place the relay
// stores under.
type Store struct {
	Bucket Bucket
	Folder string
}

func (s Store) key(k string) string {
	if s.Folder == "" {
		return k
	}
	return strings.TrimRight(s.Folder, "/") + "/" + k
}

// BucketError is a failed bucket call as this package shows it: the operation and the HTTP status, never the response's
// text, which the bucket's operator wrote (cistore's rule: no response body in output, logs or errors).
type BucketError struct {
	Op     string
	Status int // 0 when no response came
}

func (e BucketError) Error() string {
	if e.Status == 0 {
		return "the bucket could not be reached for " + e.Op
	}
	return "the bucket refused " + e.Op + ": HTTP " + strconv.Itoa(e.Status)
}

// Is makes a 404 match s3.ErrNotFound, as the client's error does.
func (e BucketError) Is(target error) bool { return target == s3.ErrNotFound && e.Status == 404 }

// plain is err as a BucketError when the bucket's client made it.
func plain(err error) error {
	var e *s3.Error
	if errors.As(err, &e) {
		return BucketError{Op: e.Op, Status: e.Status}
	}
	return err
}

// PutNew stores text under key unless the key holds an object already (false then, and nothing is written). A Head error
// other than "not found" is an error: it never goes on to write. The write itself is a conditional create, so a writer
// that raced this one's Head cannot replace the object that won.
func (s Store) PutNew(ctx context.Context, key, text string) (bool, error) {
	key = s.key(key)
	switch _, err := s.Bucket.Head(ctx, key); {
	case err == nil:
		return false, nil
	case !errors.Is(err, s3.ErrNotFound):
		return false, plain(err)
	}
	data := []byte(text)
	sha, sum := sha256.Sum256(data), md5.Sum(data)
	put, err := s.Bucket.PutIfAbsent(ctx, key, bytes.NewReader(data), int64(len(data)), hex.EncodeToString(sha[:]), base64.StdEncoding.EncodeToString(sum[:]))
	return put, plain(err)
}

var sessionLine = regexp.MustCompile(`^session (\S+) \|`)

// Compose is the plan's notes in key (time) order, each as stored and joined by a newline, from one bulk read; only
// session's when given. Empty when there are none.
func (s Store) Compose(ctx context.Context, slug, session string) ([]byte, error) {
	prefix := s.key("progress/" + slug + "/entries/")
	objects, err := s.Bucket.List(ctx, prefix)
	if err != nil {
		return nil, plain(err)
	}
	names := make([]string, 0, len(objects))
	for _, o := range objects {
		if rel := strings.TrimPrefix(o.Key, prefix); rel != "" && !strings.Contains(rel, "/") && strings.HasSuffix(rel, ".md") {
			names = append(names, rel)
		}
	}
	slices.Sort(names)
	var entries [][]byte
	for _, name := range names {
		var buf bytes.Buffer
		got, err := s.Bucket.Get(ctx, prefix+name, &buf)
		if err != nil {
			return nil, plain(err)
		}
		if got.Stored != "" && got.Stored != got.SHA256 {
			return nil, errors.New("an entry's content does not match its stored hash")
		}
		if session != "" {
			_, rest, _ := bytes.Cut(buf.Bytes(), []byte("\n"))
			if m := sessionLine.FindSubmatch(rest); m == nil || string(m[1]) != session {
				continue
			}
		}
		entries = append(entries, buf.Bytes())
	}
	return bytes.Join(entries, []byte("\n")), nil
}

// LinkTTL is how long a snapshot's link works: the review pod reads it without a key.
const LinkTTL = 24 * time.Hour

// Snapshot stores the composed log once, under snapshots/<ms>.md, and returns its signed link; "" when the plan has no
// entries. A key another snapshot holds is never signed: the next millisecond's key is tried, as append does.
func (s Store) Snapshot(ctx context.Context, slug string, nowMS func() int64) (string, error) {
	text, err := s.Compose(ctx, slug, "")
	if err != nil || len(text) == 0 {
		return "", err
	}
	for range 3 {
		key := "progress/" + slug + "/snapshots/" + strconv.FormatInt(nowMS(), 10) + ".md"
		put, err := s.PutNew(ctx, key, string(text))
		if err != nil {
			return "", err
		}
		if put {
			return s.Bucket.Presign("GET", s.key(key), LinkTTL, nil), nil
		}
	}
	return "", errors.New("no free snapshot name after several tries: nothing was signed")
}
