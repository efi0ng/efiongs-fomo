package landing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrKeyNotVerified is the deploy key a verified host has not installed: the job does not start.
var ErrKeyNotVerified = errors.New("the box has no verified read-only deploy key: it must be remade with one")

// VerifiedKey is the deploy key's bytes when their sha-256 is the one in the proof file; the caller hands the job
// these bytes, never the path, which may by then name another file.
func VerifiedKey(s Settings) ([]byte, error) {
	proof, err := os.ReadFile(s.DeployKeyProof)
	if err != nil {
		return nil, ErrKeyNotVerified
	}
	key, err := os.ReadFile(s.DeployKey)
	if err != nil || len(key) == 0 {
		return nil, ErrKeyNotVerified
	}
	sum := sha256.Sum256(key)
	if !bytes.Equal([]byte(hex.EncodeToString(sum[:])), bytes.TrimSpace(proof)) {
		return nil, ErrKeyNotVerified
	}
	return key, nil
}

// KeyFile writes the checked bytes to a private file under dir (mode 0600) for the job's lifetime; remove runs when
// the job is done.
func KeyFile(dir string, key []byte) (path string, remove func(), err error) {
	private, err := os.MkdirTemp(dir, "deploy-")
	if err != nil {
		return "", nil, fmt.Errorf("the deploy key could not be handed over: %w", err)
	}
	path = filepath.Join(private, "deploy")
	if err := os.WriteFile(path, key, 0o600); err != nil {
		os.RemoveAll(private)
		return "", nil, fmt.Errorf("the deploy key could not be handed over: %w", err)
	}
	return path, func() { os.RemoveAll(private) }, nil
}
