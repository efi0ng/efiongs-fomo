package pool

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// KindDev is the kind of a pod rented for a person's work: kept until released or the cap, never renewed, never reused.
const KindDev = "dev"

// Sort is the sort of pod a request is for: a dev pod or a review pod (the pool's own kind), with or without a card.
// An idle pod goes only to a request for its sort, image and repository included.
type Sort struct {
	Dev bool
	CPU bool // a CPU pod, no card
	// RAMGB is the least memory the repository's own setting asks of its CPU pod; 0 is the [cpu] table's. A pod keeps the
	// one it was rented with, so it is never granted to a request for another.
	RAMGB int
	// Flavours is the setting's list, set only on the sort a rental gets (a pointer keeps Sort comparable, and no pod's
	// sort has one).
	Flavours *[]string
	Landing  bool // a landing pod: new for each request, never idle
	// Terms are a landing request's own; set only on the sort a request carries into a rental, nil on a pod's sort.
	Terms *LandingTerms
	// Image is what the pod is rented from, and Registry the provider's credential for it, which only a dev pod's may have.
	Image    string
	Registry string
	// Repository, on a review or dev pod's sort, is the repository whose pods these are: one with a table in the pool file
	// has its own. "" is the pods every other request shares.
	Repository string
}

// Wanted is what a rental of the sort looks for, as a "none on offer" says it.
func (s Sort) Wanted() string {
	if s.CPU {
		return "CPU flavour"
	}
	return "card"
}

// prefixOf is the name prefix of the pods of that sort.
func (c Config) prefixOf(s Sort) string {
	if s.Dev {
		return c.Dev.NamePrefix
	}
	if s.Landing && c.Landing != nil {
		return c.Landing.NamePrefix
	}
	return c.Prefix
}

// devLimit is the most dev pods at once: max_pods less the places kept free and the landings' reserve.
func (c Config) devLimit() int { return c.MaxPods - c.Dev.KeepFree - c.reserve() }

// devCap is how long a dev pod may live.
func (c Config) devCap() time.Duration { return time.Duration(c.Dev.CapHours) * time.Hour }

// CPU is the CPU pods the pool may rent. Optional; a request for a CPU pod is refused without it. Every value is needed.
type CPU struct {
	MaxPricePerHour float64  `toml:"max_price_per_hour"` // a pod costing more is never rented
	DiskGB          int      `toml:"disk_gb"`
	Flavours        []string `toml:"flavours"` // as the provider spells them, e.g. "cpu5c"
	VCPUs           int      `toml:"vcpus"`    // the provider derives the memory from it
	RAMGB           int      `toml:"ram_gb"`   // the least memory a flavour must give at that many vCPUs
}

// Dev is the dev pods the pool may rent. Optional; a dev request is refused without it.
type Dev struct {
	NamePrefix string `toml:"name_prefix"` // every dev pod's name starts with it; ends in "-"; neither prefix begins the other
	KeepFree   int    `toml:"keep_free"`   // the places dev pods leave for others: dev pods never pass max_pods less this
	CapHours   int    `toml:"cap_hours"`   // a dev pod is removed this long after it was rented
	Image      string `toml:"image"`
	RegistryID string `toml:"registry_id"` // the provider's registry credential for the image; none when the image is public
}

func (c CPU) validate() error {
	if !(c.MaxPricePerHour > 0) || math.IsInf(c.MaxPricePerHour, 0) {
		return errors.New("cpu.max_price_per_hour is needed and must be above 0")
	}
	for name, v := range map[string]int{"disk_gb": c.DiskGB, "vcpus": c.VCPUs, "ram_gb": c.RAMGB} {
		if v <= 0 {
			return fmt.Errorf("cpu.%s is needed and must be above 0", name)
		}
	}
	if len(c.Flavours) == 0 {
		return errors.New("cpu.flavours needs at least one flavour")
	}
	return nil
}

func (c Config) validateDev() error {
	d := c.Dev
	if !prefixRe.MatchString(d.NamePrefix) {
		return errors.New(`dev.name_prefix is needed: letters, digits, _ and -, ending in "-"`)
	}
	if strings.HasPrefix(d.NamePrefix, c.Prefix) || strings.HasPrefix(c.Prefix, d.NamePrefix) {
		return fmt.Errorf("dev.name_prefix %q and prefix %q must not begin one another", d.NamePrefix, c.Prefix)
	}
	if d.KeepFree <= 0 || d.KeepFree >= c.MaxPods {
		return fmt.Errorf("dev.keep_free is needed and must be above 0 and below max_pods (%d)", c.MaxPods)
	}
	if d.CapHours <= 0 {
		return errors.New("dev.cap_hours is needed and must be above 0")
	}
	if d.Image == "" {
		return errors.New("dev.image is needed")
	}
	return nil
}
