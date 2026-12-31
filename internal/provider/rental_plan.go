package provider

import (
	"errors"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// devIdle is how long a dev pod's own watchdog waits after its lease marker goes before it removes the pod: the service
// removes a released pod at once, this is for when it cannot.
const devIdle = time.Minute

// plan is how one sort of pod is rented: what it must be, what it is made from, what it may cost and how long it lives.
type plan struct {
	want     Want
	image    string
	registry string
	disk     int
	maxPrice float64
	cap      time.Duration
	idle     time.Duration
	prefix   string
	first    []string // cards a landing request asks to try first, in order
}

// Rents is whether the provider rents that sort of pod: only RunPod rents a CPU pod, a dev pod or a pod whose image
// needs a registry credential (its account holds the image's registry login; Vast.ai sends it with each rental).
func (r *Rental) Rents(s pool.Sort) bool {
	if !s.Dev && !s.CPU && s.Registry == "" {
		return true
	}
	_, ok := r.API.(CPUAPI)
	return ok
}

func (r *Rental) planFor(s pool.Sort) (plan, error) {
	pl := plan{want: r.want(r.cards()), image: r.Config.Image, disk: r.Config.DiskGB, maxPrice: r.Config.MaxPricePerHour,
		cap: time.Duration(r.Config.CapHours) * time.Hour, idle: r.Idle, prefix: r.Prefix}
	if !r.Rents(s) {
		return pl, errors.New("this provider does not rent that sort of pod")
	}
	if s.CPU {
		if r.CPU == nil {
			return pl, errors.New("[cpu] is needed")
		}
		pl.want = Want{Cards: r.CPU.Flavours, MinVCPUs: r.CPU.VCPUs, MinRAMGB: r.CPU.RAMGB, CPU: true, DiskGB: r.CPU.DiskGB}
		pl.disk, pl.maxPrice = r.CPU.DiskGB, r.CPU.MaxPricePerHour
		if s.RAMGB > 0 {
			pl.want.Cards, pl.want.MinRAMGB = *s.Flavours, s.RAMGB
		}
	}
	if s.Landing {
		if s.LeavesOut(r.Name()) {
			return pl, errors.New("the request leaves this provider out")
		}
		if r.Landing != nil {
			pl.prefix = r.Landing.NamePrefix
		}
		if t := s.Terms; t != nil {
			pl.first = t.Cards
			if t.MaxPricePerHour > 0 {
				pl.maxPrice = min(pl.maxPrice, t.MaxPricePerHour)
			}
		}
	}
	if s.Dev {
		if r.Dev == nil {
			return pl, errors.New("[dev] is needed")
		}
		pl.image, pl.registry, pl.cap, pl.idle, pl.prefix = r.Dev.Image, r.Dev.RegistryID, time.Duration(r.Dev.CapHours)*time.Hour, devIdle, r.Dev.NamePrefix
	}
	if s.Image != "" { // the repository's own, with its own credential or none: never the default image's
		pl.image, pl.registry = s.Image, s.Registry
	}
	return pl, nil
}
