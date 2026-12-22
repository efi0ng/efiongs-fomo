// Package logtest is a bucket in memory for the tests of the progress log's tools.
package logtest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/s3"
)

// Bucket is a bucket in memory; Get gives each object's stored hash, as the real one does.
type Bucket struct {
	Objects map[string]string
	FailPut bool
}

func New(pairs ...string) *Bucket {
	b := &Bucket{Objects: map[string]string{}}
	for i := 0; i < len(pairs); i += 2 {
		b.Objects[pairs[i]] = pairs[i+1]
	}
	return b
}

func (b *Bucket) Head(_ context.Context, key string) (s3.Object, error) {
	if _, ok := b.Objects[key]; !ok {
		return s3.Object{}, &s3.Error{Op: "head", Key: key, Status: 404}
	}
	return s3.Object{Key: key}, nil
}

func (b *Bucket) PutIfAbsent(_ context.Context, key string, body io.Reader, _ int64, _, _ string) (bool, error) {
	if b.FailPut {
		return false, &s3.Error{Op: "put", Key: key, Status: 500, Code: "InternalError"}
	}
	if _, taken := b.Objects[key]; taken {
		return false, nil
	}
	data, _ := io.ReadAll(body)
	b.Objects[key] = string(data)
	return true, nil
}

func (b *Bucket) List(_ context.Context, prefix string) ([]s3.Object, error) {
	var out []s3.Object
	for k, v := range b.Objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, s3.Object{Key: k, Size: int64(len(v))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key > out[j].Key }) // not in key order: the reader sorts
	return out, nil
}

func (b *Bucket) Get(_ context.Context, key string, w io.Writer) (s3.Download, error) {
	v, ok := b.Objects[key]
	if !ok {
		return s3.Download{}, &s3.Error{Op: "get", Key: key, Status: 404}
	}
	sum := sha256.Sum256([]byte(v))
	h := hex.EncodeToString(sum[:])
	_, err := io.Copy(w, bytes.NewReader([]byte(v)))
	return s3.Download{SHA256: h, Stored: h, Size: int64(len(v))}, err
}

func (b *Bucket) Presign(method, key string, ttl time.Duration, _ map[string]string) string {
	return fmt.Sprintf("https://bucket.invalid/%s?method=%s&ttl=%s&signature=SECRET", key, method, ttl)
}
