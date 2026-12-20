package setup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// CaddyPin is the pages server's release: its linux-amd64 archive and that archive's SHA-512, which is the digest the Caddy project publishes. A new
// version means copying the digest from the release's checksums file.
type CaddyPin struct {
	Version, URL, SHA512 string
	Member               string // the program's path in the archive
	ProgramSHA256        string // the program's own SHA-256: a program already in place is run only when it has this digest
}

// DefaultCaddy is the pinned release.
var DefaultCaddy = CaddyPin{
	Version: "2.11.9",
	URL:     "https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_linux_amd64.tar.gz",
	SHA512:  "0e85544340290a16ce4bfb76fe7d65e9de1bf3a6e67f5ccfff30b30d27ea4c73e078077b7bf3e58ae60b6b12e44327705287059c775bca5782e8ee85ea7edd75",
	Member:  "caddy",

	ProgramSHA256: "a563843e11cbce39c557bd429ebb787d56f49d51d9bbb3292cd9b36b37a60cdf",
}

// Program is the server's program out of the archive, which must be the pinned one: nothing is taken from a download that differs.
func (p CaddyPin) Program(archive []byte) ([]byte, error) {
	got := sha512.Sum512(archive)
	if hex.EncodeToString(got[:]) != p.SHA512 {
		return nil, fmt.Errorf("the caddy download is not the pinned %s: its sha512 starts %s", p.Version, hex.EncodeToString(got[:])[:16])
	}
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(zr)
	for {
		head, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s is not a file in the caddy archive", p.Member)
		}
		if err != nil {
			return nil, err
		}
		if head.Name == p.Member && head.Typeflag == tar.TypeReg {
			program, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			if got := sum(program); got != p.ProgramSHA256 {
				return nil, fmt.Errorf("%s in the caddy archive has sha256 %s, expected %s", p.Member, got, p.ProgramSHA256)
			}
			return program, nil
		}
	}
}
