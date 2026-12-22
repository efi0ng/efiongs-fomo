package sources

import (
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
)

const poolConnectWait = 5 * time.Second

type natsRequester struct{ nc *nats.Conn }

func (r natsRequester) Request(subject string, data []byte, wait time.Duration) ([]byte, error) {
	msg, err := r.nc.Request(subject, data, wait)
	if err != nil {
		return nil, err
	}
	return msg.Data, nil
}
func (r natsRequester) Close() { r.nc.Close() }

// DialNATS opens one connection to the broker with the login, giving up quickly; the Monitor asks anew every minute.
func DialNATS(l broker.Login) (Requester, error) {
	nc, err := nats.Connect(l.URL, nats.UserInfo(l.User, l.Password), nats.Timeout(poolConnectWait), nats.MaxReconnects(0), nats.Name("monitor"))
	if err != nil {
		return nil, err
	}
	return natsRequester{nc}, nil
}

// RealPool is the pool reading over the real broker with the login the broker login folder holds ("" when the settings name none: the
// readings then say there is no broker login on this computer).
func RealPool(loginFolder string) PoolDeps {
	return PoolDeps{Dial: DialNATS, Login: func() (broker.Login, error) {
		if loginFolder == "" {
			return broker.Login{}, broker.ErrNoLogin
		}
		return broker.Read(loginFolder)
	}}
}
