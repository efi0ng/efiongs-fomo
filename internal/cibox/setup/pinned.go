package setup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// NatsPin is the nats-server release the broker runs: its archive's sha-256 and the sha-256 of the program inside it.
// The set-up compares the installed program with Member and never runs one it has not checked.
type NatsPin struct {
	URL, Version, SHA256 string // of the linux-amd64 archive
	MemberPath           string // the program's path in the archive
	MemberSHA256         string
}

// DefaultNats is the pinned release, the version go.mod holds.
var DefaultNats = NatsPin{
	Version:      "v2.15.3",
	URL:          "https://github.com/nats-io/nats-server/releases/download/v2.15.3/nats-server-v2.15.3-linux-amd64.tar.gz",
	SHA256:       "32e18c1e78d7ef4f86e483070eef3abb2647c3d4d67e29668077c7ad81da0797",
	MemberPath:   "nats-server-v2.15.3-linux-amd64/nats-server",
	MemberSHA256: "c1a56aca1f0210120dd816a345a7da7561ad0adee9bcac59e1be5d7d111031f2",
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Program is the nats-server program out of the archive, which must be the pinned one: nothing is taken from a download that differs.
func (p NatsPin) Program(archive []byte) ([]byte, error) {
	if got := sum(archive); got != p.SHA256 {
		return nil, fmt.Errorf("the nats-server download is not the pinned %s: its sha256 is %s, expected %s", p.Version, got, p.SHA256)
	}
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	for {
		head, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s is not a file in the nats archive", p.MemberPath)
		}
		if err != nil {
			return nil, err
		}
		if head.Name == p.MemberPath && head.Typeflag == tar.TypeReg {
			program, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			if got := sum(program); got != p.MemberSHA256 {
				return nil, fmt.Errorf("%s in the archive has sha256 %s, expected %s", p.MemberPath, got, p.MemberSHA256)
			}
			return program, nil
		}
	}
}

// Pinned fetches the Factory's programs for linux-amd64 from the release the project's pin names, and nats-server
// from its own release.
type Pinned struct {
	Source   launcher.Source
	Manifest *manifest.Manifest
	Cache    string
	NatsPin  NatsPin
}

// PlatformKey is the box's: the set-up runs on Linux x86-64 whatever computer built it.
const PlatformKey = "linux-amd64"

// Program is the pinned program's bytes; launcher.Source.Ensure checks the sha-256 on every use and keeps nothing that differs.
func (p Pinned) Program(name string) ([]byte, error) {
	path, err := p.Source.Ensure(p.Manifest, name, p.Cache, PlatformKey)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// Nats downloads the archive.
func (p Pinned) Nats() ([]byte, error) { return p.Source.Fetch(p.NatsPin.URL) }

// Caddy downloads the pages server's archive.
func (p Pinned) Caddy() ([]byte, error) { return p.Source.Fetch(DefaultCaddy.URL) }

// CacheRoot is the cache the set-up fills: the launcher's, with root's home when the environment has no HOME (a
// service gives none). It is a path on the box, so it has forward slashes wherever it is worked out.
func CacheRoot(getenv func(string) string) (string, error) {
	root, err := launcher.CacheRoot(getenv, "linux", func() (string, error) {
		if h := getenv("HOME"); h != "" {
			return h, nil
		}
		return "/root", nil
	})
	return filepath.ToSlash(root), err
}
