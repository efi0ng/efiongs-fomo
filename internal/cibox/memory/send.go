package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

// sendLimit is how long the broker has to take the connection, and then `cistore serve` to answer: both together stay
// well within the minute before the next reading.
const sendLimit = 5 * time.Second

// Sender sends a box's reading to the central broker.
type Sender struct {
	// CentralCopy and ProductCopy say which kind of box this is by being there; neither is read, as they are root's.
	// A box with neither (a one-box Droplet) sends nothing.
	CentralCopy, ProductCopy string
	Store                    string        // the box's cistore.toml: the broker's address and the driver login's file
	Limit                    time.Duration // 0: sendLimit
}

// Send gives line to `cistore serve` with the box's driver login. Its error is why the reading was not taken, in words
// that hold neither the address nor the login.
func (s Sender) Send(line string) error {
	central, err := there(s.CentralCopy)
	if err != nil {
		return err
	}
	product, err := there(s.ProductCopy)
	if err != nil {
		return err
	}
	if !central && !product {
		return nil
	}
	var store struct {
		Broker struct {
			URL               string `toml:"url"`
			DriverCredentials string `toml:"driver_credentials"`
		} `toml:"broker"`
	}
	if _, err := toml.DecodeFile(s.Store, &store); err != nil || store.Broker.URL == "" || store.Broker.DriverCredentials == "" {
		return errors.New("the log store's settings file names no broker and driver login")
	}
	login, err := brokerconf.LoadCredentials(store.Broker.DriverCredentials)
	if err != nil {
		return errors.New("the driver login cannot be read")
	}
	subject := boxreading.SubjectCentral
	if !central {
		box, ok := strings.CutPrefix(login.User, "driver-")
		if !ok || !jobs.ValidBox(box) {
			return errors.New("the driver login names no product box")
		}
		subject = boxreading.SubjectProduct(box)
	}
	limit := s.Limit
	if limit <= 0 {
		limit = sendLimit
	}
	// The client's own report of a refused publish would be a second line; LastError below has it.
	nc, err := nats.Connect(store.Broker.URL, nats.UserInfo(login.User, login.Password), nats.Name("ci-box-memory"), nats.Timeout(limit), nats.NoReconnect(),
		nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}))
	if errors.Is(err, nats.ErrAuthorization) {
		return errors.New("the broker refused the driver login")
	}
	if err != nil {
		return errors.New("the broker cannot be reached")
	}
	defer nc.Close()
	msg, err := nc.Request(subject, []byte(line), limit)
	switch {
	case errors.Is(nc.LastError(), nats.ErrPermissionViolation):
		return errors.New("the broker refused the send: its config may predate the reading")
	case errors.Is(err, nats.ErrNoResponders):
		return errors.New("nothing takes readings on the broker")
	case errors.Is(err, nats.ErrTimeout):
		return fmt.Errorf("no answer within %s", limit)
	case err != nil:
		return errors.New("the connection to the broker was lost")
	}
	var answer struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal(msg.Data, &answer) != nil {
		return errors.New("the answer was not understood")
	}
	if !answer.OK {
		return fmt.Errorf("cistore serve refused it: %s", answer.Error)
	}
	return nil
}

// there is whether the file is there.
func there(file string) (bool, error) {
	_, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("whether %s is there cannot be told", file)
	}
	return true, nil
}
