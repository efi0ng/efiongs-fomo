package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/status"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	landingfile "github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

// PodLister asks the pool at url for its pods, signed in with login.
type PodLister func(url string, login brokerlogin.Login) (pool.ListReply, error)

// ListPods is PodLister over the broker.
func ListPods(url string, login brokerlogin.Login) (pool.ListReply, error) {
	nc, err := login.Connect(url)
	if err != nil {
		return pool.ListReply{}, errors.New("the broker did not let the pool be asked")
	}
	defer nc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	reply, err := client.NATS{Conn: nc}.List(ctx, pool.ListIn{V: pool.ProtocolVersion})
	if err == nil && reply.Error != "" { // a refusal names no pods: read as a list, it would say that nothing runs
		err = errors.New("the pool refused to list its pods")
	}
	return reply, err
}

// idle is nil when this box knows of no job with a log folder: a test, a review or a landing, its own, a computer's or
// one its daemon noted on a product box. A restart of the broker empties the log store's list of jobs, so such a job would
// fail part way. A dev pod only reports, and may run. What cannot be asked counts as running.
func idle(box *cibox.Box, h Host, pods PodLister) error {
	busy := func(what string) error {
		return fmt.Errorf("%s; push again when it is done; nothing was changed", what)
	}
	cannot := func(what string) error {
		return fmt.Errorf("cannot tell whether a job runs: %s did not answer; nothing was changed", what)
	}
	_, out := h.Run(status.JobsArgs(box, "list"))
	var reply jobs.Reply
	if !status.ReadReply(out, &reply) || !reply.OK {
		return cannot("the job service")
	}
	for _, j := range reply.Jobs {
		if j.State == jobs.StateRunning {
			return busy("a job runs on this box")
		}
	}
	for _, p := range box.Central.Products {
		note, found, err := read(h, path.Join(box.ProductFolders(p).Queue, landingfile.RequestName))
		if err != nil {
			return cannot("the landing note of " + p.Box)
		}
		if found && !strings.Contains(string(note), `"retry_at"`) {
			return busy("a landing is under way on " + p.Box)
		}
	}
	l := layout{box}
	login, err := idleLogin(l, h)
	if err != nil {
		return cannot("the broker's login for this")
	}
	settings, _, err := read(h, l.poolConfig())
	if err != nil {
		return cannot("the pool's settings")
	}
	current, err := readPool(string(settings))
	if err != nil || current.Broker.URL == "" {
		return cannot("the pool's settings")
	}
	list, err := pods(current.Broker.URL, login)
	if err != nil {
		return cannot("the pool")
	}
	for _, p := range list.Pods {
		if p.Leased != nil && p.Kind != pool.KindDev {
			return busy(fmt.Sprintf("the pod %s runs a job (%s %s)", p.Name, p.Leased.Plan, p.Leased.Branch))
		}
	}
	return nil
}

// idleLogin is the login the pool is asked with: where the logins are keys, the set-up's own; else the monitor's
// password, which is nowhere on the box but in the broker's config. Only the monitor's account may list the pool's pods.
func idleLogin(l layout, h Host) (brokerlogin.Login, error) {
	data, found, err := read(h, l.pool(brokerconf.IdleCred))
	if err != nil {
		return brokerlogin.Login{}, err
	}
	var c brokerlogin.Credentials
	if found {
		if err := json.Unmarshal(data, &c); err != nil {
			return brokerlogin.Login{}, errors.New("the login is not readable")
		}
		return brokerlogin.New(c)
	}
	conf, _, err := read(h, l.pool(brokerconf.ConfigFile))
	if err != nil {
		return brokerlogin.Login{}, err
	}
	c, err = brokerconf.Login(string(conf), "monitor")
	return brokerlogin.Login{Credentials: c}, err
}
