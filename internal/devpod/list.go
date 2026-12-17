package devpod

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/guard"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Row is one dev pod. State is "working", "idle" or "" (can't tell); Unpushed is nil when it can't tell, and Detail
// names what is unpushed.
type Row struct {
	Name      string   `json:"name"`
	Plan      string   `json:"plan"`
	AgeS      int64    `json:"age_s"`
	PricePerH float64  `json:"price_per_hour"`
	Cost      float64  `json:"cost"`
	State     string   `json:"state"`
	Unpushed  *bool    `json:"unpushed"`
	Detail    []string `json:"unpushed_detail,omitempty"`
}

// List is the pool's dev pods, each asked on the pod whether it works and holds unpushed work; one that does not answer
// is left unsaid ("can't tell"), not failed.
func List(ctx context.Context, d Deps, c config.Config) ([]Row, error) {
	pods, err := devPods(ctx, d)
	if err != nil {
		return nil, err
	}
	var rows []Row
	var views []pool.PodView
	for _, p := range pods {
		row := Row{Name: p.Name, AgeS: p.AgeS, PricePerH: p.CostPerHour, Cost: p.Cost}
		if p.Leased != nil {
			row.Plan = p.Leased.Plan
		}
		rows, views = append(rows, row), append(views, p)
	}
	var wg sync.WaitGroup
	for i := range rows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ask(ctx, d, c, &rows[i], Access{Address: views[i].Address, Port: views[i].Port, User: views[i].User, HostKey: views[i].HostKey})
		}()
	}
	wg.Wait()
	return rows, nil
}

func ask(ctx context.Context, d Deps, c config.Config, row *Row, acc Access) {
	if !acc.Usable() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, lookLimit+30*time.Second)
	defer cancel()
	var out bytes.Buffer
	if rc, err := d.Dial(AsRoot, acc).Exec(ctx, guard.ProbeCommand(c.WorkUser, c.IdleIgnore), nil, &out); err == nil && rc == 0 {
		if s := strings.TrimSpace(out.String()); s == "working" || s == "idle" {
			row.State = s
		}
	}
	lines, rc, err := look(ctx, d, c, acc)
	if err != nil {
		return
	}
	unpushed := rc != 0
	row.Unpushed = &unpushed
	if unpushed && lines != "" {
		row.Detail = strings.Split(lines, "\n")
	}
}

// devPods is the pool's dev pods now; an error when it cannot say.
func devPods(ctx context.Context, d Deps) ([]pool.PodView, error) {
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, err := d.Monitor.List(lctx, pool.ListIn{V: pool.ProtocolVersion})
	if err == nil && list.Error != "" {
		err = errors.New(list.Error)
	}
	if err != nil {
		return nil, err
	}
	var pods []pool.PodView
	for _, p := range list.Pods {
		if p.Kind == pool.KindDev {
			pods = append(pods, p)
		}
	}
	return pods, nil
}

// Gone are the pods this machine kept a record of that the pool no longer lists: they removed themselves or were removed.
// Nothing is gone when the pool could not say, so a pool that does not answer never makes a live pod look gone.
func Gone(ctx context.Context, d Deps) ([]string, error) {
	pods, err := devPods(ctx, d)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, p := range pods {
		live[p.Name] = true
	}
	now := time.Now()
	if d.Clock != nil {
		now = d.Clock.Now()
	}
	dated, _ := d.State.(interface {
		Saved(name string) (time.Time, bool)
	})
	var gone []string
	for _, name := range d.State.Names() {
		if live[name] {
			continue
		}
		if dated != nil {
			if at, ok := dated.Saved(name); ok && now.Sub(at) < RecordSettle {
				continue // the pool may not list a pod just rented yet
			}
		}
		gone = append(gone, name)
	}
	return gone, nil
}

// RecordSettle is how long a pod's record is kept although the pool does not list the pod: the pool's list lags a
// rental by minutes (the Monitor's feeder waits the same).
const RecordSettle = 10 * time.Minute
