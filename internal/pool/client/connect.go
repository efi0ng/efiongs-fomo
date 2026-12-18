package client

import (
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/lease"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/rounds"
	"github.com/nats-io/nats.go"
)

// ConnectConfig reaches the broker of a pool file with the login the file names, or credentials when it is not empty;
// name is how the connection shows on the broker.
func ConnectConfig(cfg pool.Config, credentials, name string) (*nats.Conn, error) {
	if credentials == "" {
		credentials = cfg.Broker.CredentialsFile
	}
	return Connect(cfg.Broker.URL, credentials, name)
}

// LeasePool is the pool as a lease calls it, over a broker connection that close ends.
func LeasePool(cfg pool.Config, credentials, name string) (p lease.Pool, close func(), err error) {
	nc, err := ConnectConfig(cfg, credentials, name)
	if err != nil {
		return nil, nil, err
	}
	return NATS{Conn: nc}, nc.Close, nil
}

// RealClock is the lease's clock.
type RealClock struct{}

func (RealClock) Now() time.Time                         { return time.Now() }
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

var _ rounds.Clock = RealClock{}
