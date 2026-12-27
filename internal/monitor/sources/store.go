package sources

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/s3"
	"github.com/efi0ng/efiongs-fomo/internal/sigv4"
)

// The log store's bucket is read through the Factory's own bucket client (internal/s3), with the key names the box file's central Droplet holds and the
// values the Monitor's secrets files hold: no value is kept, and none is put in a message. Only the two reading commands exist here.
const (
	ciLogsPrefix = "ci-logs/"
	storeTimeout = 150 * time.Second
	refused      = 3 // the code of a command the store does not run
)

// Store runs one reading command on a bucket and returns its exit code and output (the failure's text on a non-zero code): "list PREFIX"
// prints a line of key and size for each object, "get KEY" the object's text.
type Store func(args ...string) (code int, out string)

// ReadStore lets only the two reading commands through (get and list); anything else is refused without running. The Monitor reads the
// bucket as it reads git: it never writes it.
func ReadStore(s Store) Store {
	return func(args ...string) (int, string) {
		if len(args) == 0 || (args[0] != "get" && args[0] != "list") {
			return refused, "not a reading command"
		}
		return s(args...)
	}
}

// storeConfig is a [keys] table: which key of the secrets files holds each setting of the log store.
type storeConfig struct {
	Keys struct {
		Endpoint string `toml:"endpoint"`
		Bucket   string `toml:"bucket"`
		KeyID    string `toml:"key_id"`
		Secret   string `toml:"secret"`
	} `toml:"keys"`
}

// RealStore reads the bucket the [keys] table names (the box file's), with the values of the Monitor's secrets. The secrets are read afresh
// with each command, so a key written later is seen.
func RealStore(keys string, secrets Secrets) Store {
	return func(args ...string) (int, string) {
		client, err := openStore(keys, secrets)
		if err != nil {
			return 2, err.Error()
		}
		ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
		defer cancel()
		switch {
		case len(args) == 2 && args[0] == "list":
			objects, err := client.List(ctx, args[1])
			if err != nil {
				return 1, err.Error()
			}
			var out strings.Builder
			for _, o := range objects {
				fmt.Fprintf(&out, "%s\t%d\n", o.Key, o.Size)
			}
			return 0, out.String()
		case len(args) == 2 && args[0] == "get":
			var body bytes.Buffer
			if _, err := client.Get(ctx, args[1], &body); err != nil {
				return 1, err.Error()
			}
			return 0, body.String()
		}
		return refused, "not a reading command"
	}
}

func openStore(keys string, secrets Secrets) (*s3.Client, error) {
	var cfg storeConfig
	if _, err := toml.Decode(keys, &cfg); err != nil {
		return nil, fmt.Errorf("the log store's key names can't be read")
	}
	k := cfg.Keys
	if k.Endpoint == "" || k.Bucket == "" || k.KeyID == "" || k.Secret == "" {
		return nil, fmt.Errorf("the log store's key names are not all given")
	}
	values, err := secrets()
	if err != nil {
		return nil, err
	}
	var v [4]string
	for i, name := range []string{k.Endpoint, k.Bucket, k.KeyID, k.Secret} {
		if v[i] = values[name]; v[i] == "" {
			return nil, fmt.Errorf("%s is not set in the secrets files", name)
		}
	}
	client, err := s3.New(v[0], v[1], sigv4.Creds{KeyID: v[2], Secret: v[3]})
	if err != nil {
		return nil, fmt.Errorf("the log store's endpoint is not usable")
	}
	return client, nil
}
