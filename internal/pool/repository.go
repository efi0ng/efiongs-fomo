package pool

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Repository is one repository's own images, and where its reviews run. A request names its repository only: what a pod
// is rented from is always this file's to say.
type Repository struct {
	Name     string `toml:"name"`  // owner/name; letter case does not count
	Image    string `toml:"image"` // a test's, a review's and a landing's pod
	DevImage string `toml:"dev_image,omitempty" optional:"true"`
	// DevRegistryID is the provider's registry credential for DevImage; none when that image is public.
	DevRegistryID string `toml:"dev_registry_id,omitempty" optional:"true"`
	// ReviewCPU gives the repository's reviews a CPU pod, whatever the request asks.
	ReviewCPU bool `toml:"review_cpu,omitempty" optional:"true"`
	// CPURAMGB and CPUFlavours, set together, give the repository's CPU pods that memory from those flavours in place of
	// the [cpu] table's. The vCPUs, disk and price cap stay the table's.
	CPURAMGB    int      `toml:"cpu_ram_gb,omitempty" optional:"true"`
	CPUFlavours []string `toml:"cpu_flavours,omitempty" optional:"true"`
}

// CPUSize is the CPU pod a repository asks for in place of the [cpu] table's; zero is the table's. A pod keeps the one it
// was rented with, so it is never granted to a request for another.
type CPUSize struct {
	RAMGB    int    `json:"ram_gb"`
	Flavours string `json:"flavours"` // comma-separated, so that a Sort stays comparable
}

// cpuSize is the repository's own CPU size; zero for a nil repository or one that sets none.
func (r *Repository) cpuSize() CPUSize {
	if r == nil || r.CPURAMGB == 0 {
		return CPUSize{}
	}
	return CPUSize{r.CPURAMGB, strings.Join(r.CPUFlavours, ",")}
}

func (c Config) validateCPUSize(r Repository) error {
	switch {
	case r.CPURAMGB == 0 && r.CPUFlavours == nil:
		return nil
	case r.CPURAMGB <= 0:
		return errors.New("cpu_ram_gb is needed with cpu_flavours and must be above 0")
	case len(r.CPUFlavours) == 0:
		return errors.New("cpu_flavours is needed with cpu_ram_gb: at least one flavour")
	case c.CPU == nil:
		return errors.New("cpu_ram_gb needs CPU pods: a [cpu] table (in a box file, pods.cpu_max_price_per_hour)")
	}
	return nil
}

// RepositoryName is a repository's name as the pool and its callers compare it: GitHub's names ignore letter case.
func RepositoryName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// DefaultImageLine is the line a caller prints when it named repository and the grant does not: the pod has the pool's
// default image, as the pool's file gives the repository none or the pool predates repositories. "" when there is nothing
// to say.
func DefaultImageLine(repository string, grant Reply) string {
	if repository == "" || grant.Repository == RepositoryName(repository) {
		return ""
	}
	return "the pool named no image for " + repository + ": the pod has the pool's default image"
}

var (
	ownerName = regexp.MustCompile(`^[a-z0-9._-]+/[a-z0-9._-]+$`)
	// [registry[:port]/]path[:tag][@digest]
	imageRe = regexp.MustCompile(`^([A-Za-z0-9]+([.-]+[A-Za-z0-9]+)*(:[0-9]+)?/)?` +
		namePart + `(/` + namePart + `)*` +
		`(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(@(sha256:[0-9a-f]{64}|sha512:[0-9a-f]{128}))?$`)
)

const namePart = `[A-Za-z0-9]+(([._]|__|-+)[A-Za-z0-9]+)*`

// ValidImage is whether a text can name a container image.
func ValidImage(image string) bool { return imageRe.MatchString(image) }

func (c Config) validateRepositories() error {
	seen := map[string]bool{}
	for _, r := range c.Repositories {
		name := RepositoryName(r.Name)
		var err error
		switch {
		case !ownerName.MatchString(name):
			err = errors.New("name is not owner/name")
		case seen[name]:
			err = errors.New("is named twice")
		case !ValidImage(r.Image):
			err = fmt.Errorf("image %q is not a container image", r.Image)
		case r.DevImage != "" && !ValidImage(r.DevImage):
			err = fmt.Errorf("dev_image %q is not a container image", r.DevImage)
		case r.DevRegistryID != "" && r.DevImage == "":
			err = errors.New("dev_registry_id needs a dev_image")
		case r.ReviewCPU && c.CPU == nil:
			err = errors.New("review_cpu needs CPU pods: a [cpu] table (in a box file, pods.cpu_max_price_per_hour)")
		default:
			err = c.validateCPUSize(r)
		}
		if err != nil {
			return fmt.Errorf("repository %q: %w", r.Name, err)
		}
		seen[name] = true
	}
	return nil
}

// repository is the table of a repository, by its normalised name; nil when the file has none.
func (c Config) repository(name string) *Repository {
	for i := range c.Repositories {
		if RepositoryName(c.Repositories[i].Name) == name {
			return &c.Repositories[i]
		}
	}
	return nil
}

// imageFor is the image a repository's pod is rented from, with the provider's registry credential for it. own is false
// when the repository gives no image for the pod, which then has the pool's default one; so does a nil repository. A
// repository's own image has its own credential or none, whatever its name.
func (c Config) imageFor(r *Repository, dev bool) (image, registry string, own bool) {
	switch {
	case r != nil && !dev:
		return r.Image, "", true
	case r != nil && r.DevImage != "":
		return r.DevImage, r.DevRegistryID, true
	case dev && c.Dev != nil:
		return c.Dev.Image, c.Dev.RegistryID, false
	case !dev && c.Rental != nil:
		return c.Rental.Image, "", false
	}
	return "", "", false
}
