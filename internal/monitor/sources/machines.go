package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/provider/rest"
	"github.com/efi0ng/efiongs-fomo/internal/provider/runpod"
	"github.com/efi0ng/efiongs-fomo/internal/provider/vast"
)

// The rented GPU machines on RunPod and Vast.ai. A machine is the Factory's when its name begins as a listed project's Factory settings say
// (PodNames); every other machine the account rents is counted, never named, as the rest. Each machine is counted once, at the provider's
// price. One source per provider, so one provider failing does not hide the other's machines.
const (
	machinesEvery = 60 * time.Second
	balanceEvery  = 600 * time.Second
)

// UnknownCard is a machine's card when the provider names none: a CPU pod.
const UnknownCard = "unknown card"

// Machine status words.
const (
	Running  = "running"
	Starting = "starting"
	Stopped  = "stopped"
)

// Machine is one rented machine of the Factory's. Project and Kind come from its name: the listed project whose pods begin that way and the
// kind of pod (project.Pod's kinds).
type Machine struct {
	Provider    string // "runpod" or "vastai"
	ID          string
	Name        string // what the provider calls it; the pool's rows join on it
	Card        string
	Status      string
	Project     string
	Kind        string
	AgeS        *float64 // since it was created (RunPod) or last started (Vast.ai); nil when not known
	CostPerHour float64  // while it runs
	DiskPerHour *float64 // what a stopped machine's disk still costs; nil when the provider does not say
}

// costsPerHour is what a machine costs now: its running price, or its disk when stopped.
func costsPerHour(status string, running float64, disk *float64) float64 {
	if status == Stopped {
		if disk != nil {
			return *disk
		}
		return 0
	}
	return running
}

// CostsPerHour is what it costs now: its running price, or its disk when stopped.
func (m Machine) CostsPerHour() float64 { return costsPerHour(m.Status, m.CostPerHour, m.DiskPerHour) }

// Landing says it is a landing's pod (a trial's too): leased from the pool like the others, but shown as the CI machine's row.
func (m Machine) Landing() bool { return strings.HasSuffix(m.Kind, "landing") }

// Rest is the machines of the account that are not the Factory's: how many and what they cost together an hour. No name is kept.
type Rest struct {
	Count       int
	CostPerHour float64
}

// Machines is what one provider lists: the Factory's machines, and the rest as a count and a cost. Up and the cost let the headline count the
// Factory's like a runner.
type Machines struct {
	Machines []Machine
	Rest     Rest
}

// Up is whether the provider lists any machine of the Factory's.
func (m Machines) Up() bool { return len(m.Machines) > 0 }

// CostPerHour is what the Factory's machines cost together; the rest's is Rest.CostPerHour.
func (m Machines) CostPerHour() float64 {
	sum := 0.0
	for _, x := range m.Machines {
		sum += x.CostsPerHour()
	}
	return sum
}

type providerClient struct {
	rest *rest.Client
	key  string
	now  time.Time
}

// get is one call; a failure is plain words, with the provider's own text (its key taken out) kept for the log.
func (c providerClient) get(path string, into any) error {
	status, err := c.rest.Do(context.Background(), http.MethodGet, path, nil, into)
	if err == nil {
		return nil
	}
	detail := strings.ReplaceAll(err.Error(), c.key, "***")
	switch {
	case status == 0:
		return unavailableBecause(detail, "%s could not be reached", c.rest.Service)
	case status >= 300:
		return unavailableBecause(detail, "%s refused the question (%d)", c.rest.Service, status)
	}
	return unavailableBecause(detail, "%s's answer wasn't understood", c.rest.Service)
}

func seconds(from, now time.Time) *float64 {
	s := max(now.Sub(from).Seconds(), 0)
	return &s
}

func runpodMachines(c providerClient) ([]Machine, error) {
	var found []Machine
	cursor := ""
	seen := pages{list: "RunPod's list of pods"}
	for {
		path := "/pods?limit=100"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var page struct {
			Pods []struct {
				ID        string  `json:"id"`
				Name      string  `json:"name"`
				Status    string  `json:"status"`
				Cost      float64 `json:"cost"`
				CreatedAt string  `json:"createdAt"`
				GPU       *struct {
					ID string `json:"id"`
				} `json:"gpu"`
			} `json:"pods"`
			Pagination struct {
				HasNext    bool   `json:"hasNextPage"`
				NextCursor string `json:"nextCursor"`
			} `json:"pagination"`
		}
		if err := c.get(path, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Pods {
			status := map[string]string{"RUNNING": Running, "PROVISIONING": Starting, "STARTING": Starting}[p.Status]
			if status == "" {
				status = Stopped
			}
			card := UnknownCard
			if p.GPU != nil && p.GPU.ID != "" {
				card = p.GPU.ID
			}
			m := Machine{Provider: "runpod", ID: p.ID, Name: p.Name, Card: card, Status: status, CostPerHour: p.Cost}
			if at, err := time.Parse(time.RFC3339Nano, p.CreatedAt); err == nil {
				m.AgeS = seconds(at, c.now)
			}
			found = append(found, m)
		}
		if !page.Pagination.HasNext {
			return found, nil
		}
		if err := seen.next(page.Pagination.NextCursor); err != nil {
			return nil, err
		}
		cursor = page.Pagination.NextCursor
	}
}

var vastStopped = []string{"exited", "stopped", "offline"}

// vastMachines reads every page of the list: v1 gives at most 25 instances a page, and next_token asks for the next.
func vastMachines(c providerClient) ([]Machine, error) {
	var found []Machine
	path := "/v1/instances/"
	seen := pages{list: "Vast.ai's list of instances"}
	for {
		var page struct {
			Instances []struct {
				ID           json.Number `json:"id"`
				Label        string      `json:"label"`
				GPUName      string      `json:"gpu_name"`
				ActualStatus string      `json:"actual_status"`
				StartDate    *float64    `json:"start_date"`
				DphTotal     float64     `json:"dph_total"`
				StorageCost  *float64    `json:"storage_total_cost"`
			} `json:"instances"`
			NextToken string `json:"next_token"`
		}
		if err := c.get(path, &page); err != nil {
			return nil, err
		}
		for _, i := range page.Instances {
			status := Starting
			switch {
			case i.ActualStatus == "running":
				status = Running
			case slices.Contains(vastStopped, i.ActualStatus):
				status = Stopped
			}
			card := i.GPUName
			if card == "" {
				card = UnknownCard
			}
			m := Machine{Provider: "vastai", ID: i.ID.String(), Name: i.Label, Card: card, Status: status, CostPerHour: i.DphTotal, DiskPerHour: i.StorageCost}
			if i.StartDate != nil && status == Running {
				m.AgeS = seconds(time.Unix(int64(*i.StartDate), 0), c.now)
			}
			found = append(found, m)
		}
		if page.NextToken == "" {
			return found, nil
		}
		if err := seen.next(page.NextToken); err != nil {
			return nil, err
		}
		path = "/v1/instances/?after_token=" + url.QueryEscape(page.NextToken)
	}
}

func runpodBalance(c providerClient) (float64, error) {
	var b struct {
		Amount *float64 `json:"balanceAmount"`
	}
	if err := c.get("/billing/balance", &b); err != nil {
		return 0, err
	}
	if b.Amount == nil {
		return 0, unavailable("RunPod gave no balance in its answer")
	}
	return *b.Amount, nil
}

func vastBalance(c providerClient) (float64, error) {
	var b struct {
		Credit *float64 `json:"credit"`
	}
	if err := c.get("/v0/users/current/", &b); err != nil {
		return 0, err
	}
	if b.Credit == nil {
		return 0, unavailable("Vast.ai gave no balance in its answer")
	}
	return *b.Credit, nil
}

var providers = map[string]struct {
	label   string
	keys    []string
	api     string
	list    func(providerClient) ([]Machine, error)
	balance func(providerClient) (float64, error)
}{
	"runpod": {"RunPod", keyRunPod, runpod.BaseURL, runpodMachines, runpodBalance},
	"vastai": {"Vast.ai", []string{keyVastAI}, vast.BaseURL, vastMachines, vastBalance},
}

// Providers are the names of the providers, in the order they are shown.
var Providers = []string{"runpod", "vastai"}

// ProviderDeps are what a provider's readings need.
type ProviderDeps struct {
	HTTP    *http.Client // nil: the usual client with its time limit
	Secrets Secrets
	Wait    func(context.Context, time.Duration) error // between two asks of a provider that says "too often"; nil follows the clock
	Now     func() time.Time
	Pods    PodNames
}

// keys are the account's keys that are set, each once: one account may have several.
func (d ProviderDeps) keys(provider string) ([]string, error) {
	p := providers[provider]
	values, err := d.Secrets()
	if err != nil {
		return nil, unavailableBecause(err.Error(), "the secrets files can't be read")
	}
	var keys []string
	for _, name := range p.keys {
		if v := values[name]; v != "" && !slices.Contains(keys, v) {
			keys = append(keys, v)
		}
	}
	if len(keys) == 0 {
		return nil, unavailable("%s is not set", p.keys[0])
	}
	return keys, nil
}

func (d ProviderDeps) client(provider, key string) providerClient {
	p := providers[provider]
	r := rest.New(p.api, key, p.label)
	if d.HTTP != nil {
		r.HTTP = d.HTTP
	}
	if d.Wait != nil {
		r.Wait = d.Wait
	}
	return providerClient{rest: r, key: key, now: d.Now().UTC()}
}

// ReadMachines is every machine the provider lists, under each of the account's keys, each once: the Factory's, and the rest counted. A
// machine is the Factory's when its name begins as a listed project's pods do; the rest keeps nothing of a machine but its price.
func ReadMachines(d ProviderDeps, provider string) (Machines, error) {
	keys, err := d.keys(provider)
	if err != nil {
		return Machines{}, err
	}
	var out Machines
	seen := map[string]bool{}
	for _, key := range keys {
		listed, err := providers[provider].list(d.client(provider, key))
		if err != nil {
			return Machines{}, err
		}
		for _, m := range listed {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			if name, ours := d.Pods.Of(m.Name); ours {
				m.Project, m.Kind = name.Project, name.Kind
				out.Machines = append(out.Machines, m)
				continue
			}
			out.Rest.Count++
			out.Rest.CostPerHour += m.CostsPerHour()
		}
	}
	return out, nil
}

// MachinesSource asks one provider every 60 s.
func MachinesSource(d ProviderDeps, provider string) Source {
	return Named{N: "machines_" + provider, L: providers[provider].label, Do: func() (any, error) { return ReadMachines(d, provider) }}
}

// Balance is the credit a provider has left, in dollars.
type Balance struct{ Amount float64 }

// ReadBalance is the credit left in the account, asked with its first key.
func ReadBalance(d ProviderDeps, provider string) (Balance, error) {
	keys, err := d.keys(provider)
	if err != nil {
		return Balance{}, err
	}
	amount, err := providers[provider].balance(d.client(provider, keys[0]))
	return Balance{amount}, err
}

// BalanceSource asks one provider every 10 minutes.
func BalanceSource(d ProviderDeps, provider string) Source {
	return Named{N: "balance_" + provider, L: providers[provider].label, Do: func() (any, error) { return ReadBalance(d, provider) }}
}

// maxProviderPages bounds a provider's list: a provider gives 25 to 100 machines a page.
const maxProviderPages = 50

// pages ends a paged list that never ends: a cursor given before, or more pages than maxProviderPages, is an error, never a
// reading that asks forever.
type pages struct {
	list string
	seen []string
}

func (p *pages) next(cursor string) error {
	if slices.Contains(p.seen, cursor) || len(p.seen) >= maxProviderPages {
		return fmt.Errorf("%s never ended", p.list)
	}
	p.seen = append(p.seen, cursor)
	return nil
}
