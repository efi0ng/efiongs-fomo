package cibox

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"slices"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// BoxPods is what a central Droplet's pool rents: what the Factory cannot know for every Droplet. No image has a
// default, since one that lacks what a pod needs leaves every pod unusable.
type BoxPods struct {
	// Image is the pod's for a test or a review, and DevImage the dev pod's; DevRegistryID is the provider's credential for a private one.
	Image         string `toml:"image"`
	DevImage      string `toml:"dev_image"`
	DevRegistryID string `toml:"dev_registry_id" optional:"true"`
	// MinCUDA is the least CUDA version the image runs on.
	MinCUDA         string  `toml:"min_cuda"`
	MaxPods         int     `toml:"max_pods"`
	MaxPricePerHour float64 `toml:"max_price_per_hour"`
	// CPUMaxPricePerHour caps a CPU pod; left out, the pool rents none.
	CPUMaxPricePerHour float64 `toml:"cpu_max_price_per_hour" optional:"true"`
	// Reserve is the places only landings may take, and KeepFree those dev pods leave for others.
	Reserve   int           `toml:"reserve" optional:"true"`
	KeepFree  int           `toml:"keep_free" optional:"true"`
	DiskGB    int           `toml:"disk_gb" optional:"true"`
	MinVCPUs  int           `toml:"min_vcpus" optional:"true"`
	MinRAMGB  int           `toml:"min_ram_gb" optional:"true"`
	Providers []BoxProvider `toml:"provider"`
	// Repositories are those with pod images of their own.
	Repositories []pool.Repository `toml:"repository" optional:"true"`
}

// BoxProvider is one provider the pool rents from, in the order they are tried. KeySecret names the key, never holds it.
type BoxProvider struct {
	Name       string   `toml:"name"`
	KeySecret  string   `toml:"key_secret"`
	Cards      []string `toml:"cards"`
	LaunchMode string   `toml:"launch_mode" optional:"true"`
}

var (
	cudaVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
)

// defaults are the Factory's own values for what the file leaves out.
func (p *BoxPods) defaults(md toml.MetaData) {
	for _, d := range []struct {
		key   string
		value *int
		def   int
	}{{"reserve", &p.Reserve, 1}, {"keep_free", &p.KeepFree, 2}, {"disk_gb", &p.DiskGB, 40}, {"min_vcpus", &p.MinVCPUs, 8}, {"min_ram_gb", &p.MinRAMGB, 16}} {
		if !md.IsDefined("pods", d.key) {
			*d.value = d.def
		}
	}
	if md.IsDefined("pods", "cpu_max_price_per_hour") && p.CPUMaxPricePerHour == 0 {
		p.CPUMaxPricePerHour = -1 // written as 0: refused, never read as "no CPU pods"
	}
}

// validate refuses by name what the pool could not use; the relations between the counts are the pool's own to say.
func (p BoxPods) validate(f *BoxFile) error {
	for _, image := range [][2]string{{"pods.image", p.Image}, {"pods.dev_image", p.DevImage}} {
		if !pool.ValidImage(image[1]) {
			return fmt.Errorf("%s %q is not a container image", image[0], image[1])
		}
	}
	for _, price := range []struct {
		key   string
		value float64
		given bool
	}{{"pods.max_price_per_hour", p.MaxPricePerHour, true}, {"pods.cpu_max_price_per_hour", p.CPUMaxPricePerHour, p.CPUMaxPricePerHour != 0}} {
		if price.given && (!(price.value > 0) || math.IsInf(price.value, 0)) {
			return fmt.Errorf("%s must be dollars above 0", price.key)
		}
	}
	if !cudaVersion.MatchString(p.MinCUDA) {
		return fmt.Errorf("pods.min_cuda %q is not a version like 12.8", p.MinCUDA)
	}
	for _, n := range []struct {
		key   string
		value int
	}{{"reserve", p.Reserve}, {"keep_free", p.KeepFree}, {"disk_gb", p.DiskGB}, {"min_vcpus", p.MinVCPUs}, {"min_ram_gb", p.MinRAMGB}} {
		if n.value <= 0 {
			return fmt.Errorf("pods.%s must be above 0", n.key)
		}
	}
	for _, provider := range p.Providers {
		switch {
		case provider.Name != "runpod" && provider.Name != "vast":
			return fmt.Errorf("pods.provider.name %q is not runpod or vast", provider.Name)
		case !slices.Contains(f.Secrets.Box, provider.KeySecret):
			return fmt.Errorf("pods.provider.key_secret %q is not in secrets.box: the box would never be sent it", provider.KeySecret)
		}
	}
	c := centralPoolConfig(f)
	err := c.Validate()
	if err == nil {
		err = c.Rental.Validate()
	}
	if err != nil {
		return fmt.Errorf("pods: the pool would refuse its settings: %w", err)
	}
	return nil
}

// CentralPool is a central Droplet's pool settings, with the marks a start fills.
func (b *Box) CentralPool() pool.Config { return centralPoolConfig(b.Central) }

// centralPoolConfig is a central Droplet's pool settings, with the marks a start fills.
func centralPoolConfig(f *BoxFile) pool.Config {
	p := f.Pods
	c := pool.Config{
		Prefix: "factory-review-", MaxPods: p.MaxPods, LeaseMinutes: 15, IdleMinutes: 5, BackstopMinutes: 15,
		Broker: pool.Broker{Listen: "@TAILNET_IP@:4222", StoreDir: "/var/lib/nats/js", URL: "nats://@TAILNET_NAME@:4222", CredentialsFile: "@CREDENTIALS_FILE@"},
		Rental: &pool.Rental{
			MaxPricePerHour: p.MaxPricePerHour, CapHours: 12, Image: p.Image, DiskGB: p.DiskGB, MinVCPUs: p.MinVCPUs, MinRAMGB: p.MinRAMGB,
			MinCUDA: p.MinCUDA, SSHKeyFile: "/etc/pod-pool/ssh_key", PublicKeys: []string{"@AGENT_PUBLIC_KEY@"},
		},
		Dev:     &pool.Dev{NamePrefix: "factory-dev-", KeepFree: p.KeepFree, CapHours: 12, Image: p.DevImage, RegistryID: p.DevRegistryID},
		Landing: &pool.Landing{Reserve: p.Reserve, NamePrefix: "factory-ci-"},

		Repositories: p.Repositories,
	}
	for _, provider := range p.Providers {
		c.Rental.Providers = append(c.Rental.Providers, pool.Endpoint{Name: provider.Name, KeyEnv: provider.KeySecret, Cards: provider.Cards, LaunchMode: provider.LaunchMode})
	}
	if p.CPUMaxPricePerHour > 0 {
		c.CPU = &pool.CPU{MaxPricePerHour: p.CPUMaxPricePerHour, DiskGB: 40, Flavours: []string{"cpu5c", "cpu3c"}, VCPUs: 4, RAMGB: 8}
	}
	return c
}

func poolText(c pool.Config) (string, error) {
	var b bytes.Buffer
	enc := toml.NewEncoder(&b)
	enc.Indent = ""
	if err := enc.Encode(c); err != nil {
		return "", fmt.Errorf("the pool settings cannot be written: %w", err)
	}
	return b.String(), nil
}

// RefreshedPool is a central Droplet's pool file as its box file now has it, keeping what the box's own file says of the
// box itself: the broker's place and the agent's public key, with the keys of the computers of list after it.
func (b *Box) RefreshedPool(old pool.Config, list computers.List) (string, error) {
	c := centralPoolConfig(b.Central)
	c.Broker = old.Broker
	if old.Rental == nil || len(old.Rental.PublicKeys) == 0 || old.Broker.URL == "" {
		return "", fmt.Errorf("the box's pool file has no broker address or agent key to keep")
	}
	c.Rental.PublicKeys = PoolKeys(old.Rental.PublicKeys, list, list)
	return poolText(c)
}
