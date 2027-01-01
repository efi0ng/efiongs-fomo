package computers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nats-io/nkeys"
	"golang.org/x/crypto/ssh"

	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// SSHKeyFile is the computer's own ssh key to pods, beside its logins.
const SSHKeyFile = "computer_ssh_key"

// MakeKeys makes this computer's keys in folder, each only when it is not there, and gives its public halves under name.
// The files are new ones: the login files beside them are not touched.
func MakeKeys(folder, name string) (Computer, error) {
	c := Computer{Name: name}
	for _, account := range Accounts {
		public, err := brokerKey(brokerlogin.KeyFile(filepath.Join(folder, account+".json")), readOrMake)
		if err != nil {
			return Computer{}, err
		}
		*c.Key(account) = public
	}
	public, err := sshKey(filepath.Join(folder, SSHKeyFile), name, readOrMake)
	if err != nil {
		return Computer{}, err
	}
	c.SSH = public
	return c, c.Check()
}

// Own are the public halves of the keys this computer has in folder, under no name; none is made. A key that is not
// there is an error.
func Own(folder string) (Computer, error) {
	var c Computer
	read := func(path string, _ func() ([]byte, error)) ([]byte, error) { return os.ReadFile(path) }
	for _, account := range Accounts {
		public, err := brokerKey(brokerlogin.KeyFile(filepath.Join(folder, account+".json")), read)
		if err != nil {
			return Computer{}, err
		}
		*c.Key(account) = public
	}
	public, err := sshKey(filepath.Join(folder, SSHKeyFile), "", read)
	c.SSH = public
	return c, err
}

// readOrMake is the file's content, made with create and written for this user alone when the file is not there.
func readOrMake(path string, create func() ([]byte, error)) ([]byte, error) {
	data, err := os.ReadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	if data, err = create(); err != nil {
		return nil, err
	}
	return data, privatefile.Write(path, data)
}

// reader gives a key file: readOrMake, or a read that makes nothing.
type reader func(path string, create func() ([]byte, error)) ([]byte, error)

func brokerKey(path string, get reader) (string, error) {
	seed, err := get(path, func() ([]byte, error) {
		kp, err := nkeys.CreateUser()
		if err != nil {
			return nil, err
		}
		return kp.Seed()
	})
	if err != nil {
		return "", err
	}
	kp, err := nkeys.FromSeed([]byte(strings.TrimSpace(string(seed))))
	if err != nil {
		return "", fmt.Errorf("%s does not hold a key", path)
	}
	return kp.PublicKey()
}

func sshKey(path, name string, get reader) (string, error) {
	data, err := get(path, func() ([]byte, error) {
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		block, err := ssh.MarshalPrivateKey(private, name)
		if err != nil {
			return nil, err
		}
		return pem.EncodeToMemory(block), nil
	})
	if err != nil {
		return "", err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return "", fmt.Errorf("%s does not hold a key", path)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " " + name, nil
}

// PodKeys are the private keys this computer offers a pod, its own first: the one beside sharedKeyFile, then that file,
// the key every computer shares. One of the two is enough.
func PodKeys(sharedKeyFile string) ([][]byte, error) {
	var keys [][]byte
	for _, file := range []string{filepath.Join(filepath.Dir(sharedKeyFile), SSHKeyFile), sharedKeyFile} {
		data, err := os.ReadFile(file)
		switch {
		case err == nil:
			keys = append(keys, data)
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	if len(keys) == 0 {
		_, err := os.ReadFile(sharedKeyFile)
		return nil, err
	}
	return keys, nil
}

// PodClient is the ssh client of this computer to the pool's pods, from PodKeys.
func PodClient(sharedKeyFile string) (*podssh.Client, error) {
	keys, err := PodKeys(sharedKeyFile)
	if err != nil {
		return nil, fmt.Errorf("the pool's SSH key cannot be read: %w", err)
	}
	return podssh.NewClient(keys[0], keys[1:]...)
}
