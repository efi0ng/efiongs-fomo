// Package callerkey is the caller's own SSH key: made when missing, readable by its user alone on every system, so OpenSSH
// and Herdr accept it.
package callerkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/crypto/ssh"

	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// Ensure reads the caller's private key, making it (ed25519, no passphrase, readable by its user only) when the file is
// missing. The rights are set before the key is written, and a key that appeared since the read is never written over.
func Ensure(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the SSH key %s cannot be read: %w", path, errors.Unwrap(err))
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "dev-pod")
	if err != nil {
		return nil, err
	}
	data = pem.EncodeToMemory(block)
	if err := privatefile.WriteUnchanged(path, data, privatefile.Absent); err != nil {
		return nil, fmt.Errorf("the SSH key %s cannot be made: %w", path, err)
	}
	return data, nil
}
