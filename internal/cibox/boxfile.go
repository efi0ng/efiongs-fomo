package cibox

import (
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// BoxFile is a central Droplet's box file: what one Droplet really differs in, from a private repository. Everything else
// is the Factory's own (central.go). Every key is required unless tagged optional.
type BoxFile struct {
	Droplet BoxDroplet `toml:"droplet"`
	App     BoxApp     `toml:"app"`
	// Pods is what the Droplet's pool rents.
	Pods BoxPods `toml:"pods"`
	// Products are those whose landing queue the central daemon keeps.
	Products []Product `toml:"product"`
	// Caretakers are the repositories with a map caretaker and no landing queue: no product box runs their code.
	Caretakers []RepoCaretaker `toml:"caretaker" optional:"true"`
	Review     BoxReview       `toml:"review"`
	Secrets    struct {
		Box           []string `toml:"box"`
		Required      []string `toml:"required"`
		Trial         []string `toml:"trial"`
		TrialRequired []string `toml:"trial_required"`
		// PodOAuth names the settings that hold the pod OAuth client's id and secret.
		PodOAuth []string `toml:"pod_oauth"`
	} `toml:"secrets"`
	Names struct {
		Box      []string `toml:"box"`
		Settable []string `toml:"settable"`
	} `toml:"settings"`
	// DevPod is what this computer's dev pods need in their machine file.
	DevPod *DevPod `toml:"dev_pod"`
	// Text is the file as it goes to the box, with line feeds.
	Text string `toml:"-" optional:"true"`
}

// BoxDroplet is the central Droplet and its names on the tailnet. Region left out is the one with the lowest round trip.
type BoxDroplet struct {
	Name   string `toml:"name"`
	Region string `toml:"region" optional:"true"`
	Size   string `toml:"size" optional:"true"`
	Image  string `toml:"image" optional:"true"`
	SwapGB int    `toml:"swap_gb" optional:"true"`
	// Tag is the Droplet's tailnet tag, and PodTag the one the pods it rents join with.
	Tag    string `toml:"tag"`
	PodTag string `toml:"pod_tag"`
	// BrokerKeys makes a key for each service and product box in place of a password, at the next start.
	BrokerKeys bool `toml:"broker_keys" optional:"true"`
}

// BoxApp is the central daemon's GitHub App, the landing bot and the review desk's; its two secrets are named, never held.
type BoxApp struct {
	BotLogin       string `toml:"bot_login"`
	BotID          int64  `toml:"bot_id"`
	ClientIDSecret string `toml:"client_id_secret"`
	KeyFileSecret  string `toml:"key_file_secret"`
}

// Product is one repository whose queue the central daemon keeps, and the box that runs its code. Tag is here and not in
// the product's own settings, so a product cannot choose what the tailnet lets its box reach.
type Product struct {
	Repo string `toml:"repo"` // owner/name
	Box  string `toml:"box"`
	Tag  string `toml:"tag"`
	// Settings is the path of the product box's settings file in the product's repository.
	Settings string `toml:"settings"`
	// DeployKey is this computer's copy of the repository's read-only deploy key, a path below the user's home:
	// DefaultDeployKeyFile when left out. GitHub lets a deploy key into one repository only, so no two share one.
	DeployKey string `toml:"deploy_key" optional:"true"`
	// LogPrefix is the product's place in the log store: "." (the store's own) when left out, so only one product may leave it out.
	LogPrefix string `toml:"log_prefix" optional:"true"`
	// Caretaker is what the central map caretaker job of this product needs beyond the product's own [[daemon.caretaker]]; nil for none.
	Caretaker *BoxCaretaker `toml:"caretaker"`
}

// BoxReview is the review desk.
type BoxReview struct {
	// ModelKeySecret names the shared model key of the desk's reviews; with none, a repository that names no key of its
	// own has no paid key.
	ModelKeySecret string          `toml:"model_key_secret" optional:"true"`
	Repos          []BoxReviewRepo `toml:"repo"`
}

// BoxReviewRepo is one repository whose reviews the desk answers. The App reads it; its review pod clones it over https
// when its settings say so, else with a read-only deploy key.
type BoxReviewRepo struct {
	Name         string `toml:"name"`
	Config       string `toml:"config"`
	Template     string `toml:"template"`
	TemplateFrom string `toml:"template_from" optional:"true"`
	// DeployKey is this computer's copy of the repository's key, a path below the user's home: left out for a public
	// repository, and refused for a product's, which is read with the product's.
	DeployKey string `toml:"deploy_key" optional:"true"`
	// ModelKeySecret names the repository's own model key, in place of the shared one.
	ModelKeySecret string `toml:"model_key_secret" optional:"true"`
}

// The tables and keys a box file may not name: the Factory's own values, which a central Droplet takes.
var (
	factoryTables = []string{"users", "folders", "services", "programs", "pool", "daemon", "pc", "trial", "sweep", "job", "pages", "map_caretaker"}
	factoryKeys   = []string{"droplet.label", "droplet.host_key", "secrets.bucket"}
)

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

var (
	ownerName   = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	tailnetName = regexp.MustCompile(`^tag:[A-Za-z][A-Za-z0-9-]*$`)
)

// ParseBoxFile reads a box file, which source names in a refusal: a Factory constant, an unknown key and a missing or
// unusable one are refused by name.
func ParseBoxFile(text, source string) (*BoxFile, error) {
	text = LF(text)
	var f BoxFile
	md, err := toml.Decode(text, &f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	for _, key := range md.Keys() {
		if slices.Contains(factoryTables, key[0]) || slices.Contains(factoryKeys, key.String()) {
			return nil, fmt.Errorf("%s: %s is a Factory constant: a box file does not name it", source, key)
		}
	}
	f = BoxFile{}
	if md, err = tomlstrict.DecodeMeta(text, source, &f); err != nil {
		return nil, err
	}
	for _, d := range []struct {
		key   string
		value *string
		def   string
	}{{"region", &f.Droplet.Region, ""}, {"size", &f.Droplet.Size, defaultSize}, {"image", &f.Droplet.Image, defaultImage}} {
		switch {
		case !md.IsDefined("droplet", d.key):
			*d.value = d.def
		case strings.TrimSpace(*d.value) == "":
			return nil, fmt.Errorf("%s: droplet.%s is empty", source, d.key)
		}
	}
	if !md.IsDefined("droplet", "swap_gb") {
		f.Droplet.SwapGB = defaultSwapGB
	}
	f.Pods.defaults(md)
	for i := range f.Products { // md cannot see inside a list: an empty place reads as left out
		if strings.TrimSpace(f.Products[i].LogPrefix) == "" {
			f.Products[i].LogPrefix = "."
		}
		if strings.TrimSpace(f.Products[i].DeployKey) == "" {
			f.Products[i].DeployKey = DefaultDeployKeyFile
		}
	}
	if err := f.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	f.Text = text
	return &f, nil
}

func (f *BoxFile) validate() error {
	if err := nonEmpty(reflect.ValueOf(*f), nil); err != nil {
		return err
	}
	switch {
	case !hostName.MatchString(f.Droplet.Name):
		return fmt.Errorf("droplet.name %q is not a host name (lower-case letters, digits and -)", f.Droplet.Name)
	case strings.HasPrefix(f.Droplet.Name+"-", centralTrial.NamePrefix):
		return fmt.Errorf("droplet.name %q is a trial's name: %s begins one", f.Droplet.Name, centralTrial.NamePrefix)
	case f.Droplet.SwapGB <= 0:
		return fmt.Errorf("droplet.swap_gb must be above 0")
	case !slices.Contains(f.Secrets.Box, f.App.ClientIDSecret):
		return fmt.Errorf("app.client_id_secret %q is not in secrets.box: the box would never be sent it", f.App.ClientIDSecret)
	case len(f.Secrets.PodOAuth) != 2:
		return fmt.Errorf("secrets.pod_oauth names two settings: the client's id and its secret")
	}
	for _, t := range [][2]string{{"droplet.tag", f.Droplet.Tag}, {"droplet.pod_tag", f.Droplet.PodTag}} {
		if !tailnetName.MatchString(t[1]) {
			return fmt.Errorf("%s %q is not a tailnet tag (tag:name)", t[0], t[1])
		}
	}
	if err := f.Pods.validate(f); err != nil {
		return err
	}
	if err := f.validateProducts(); err != nil {
		return err
	}
	if err := f.validateCaretakers(); err != nil {
		return err
	}
	if err := f.validateReview(); err != nil {
		return err
	}
	return f.DevPod.validate()
}

func (f *BoxFile) validateProducts() error {
	repos, boxes, places := map[string]bool{}, map[string]bool{f.Droplet.Name: true}, map[string]bool{}
	deployKeys := map[string]bool{}
	for _, p := range f.Products {
		switch {
		case !ownerName.MatchString(p.Repo) || slices.ContainsFunc(strings.Split(p.Repo, "/"), dots): // the copy's folder is made from it
			return fmt.Errorf("product.repo %q is not owner/name", p.Repo)
		case repos[strings.ToLower(p.Repo)]:
			return fmt.Errorf("product.repo %q is given twice", p.Repo)
		case !hostName.MatchString(p.Box):
			return fmt.Errorf("product.box %q is not a host name (lower-case letters, digits and -)", p.Box)
		case boxes[p.Box]:
			return fmt.Errorf("product.box %q is already a box of this file", p.Box)
		case shadowed(boxes, p.Box) != "":
			return fmt.Errorf("product.box %q cannot be told from the box %q on the tailnet, which names a second machine of one name with -1", p.Box, shadowed(boxes, p.Box))
		case len(p.Box) > maxProductBox:
			return fmt.Errorf("product.box %q is over %d characters, too long for its job kinds", p.Box, maxProductBox)
		case !filepath.IsLocal(filepath.FromSlash(p.DeployKey)):
			return fmt.Errorf("product.deploy_key %q must be a path inside the user's home", p.DeployKey)
		case deployKeys[path.Clean(p.DeployKey)]:
			return fmt.Errorf("product.deploy_key %q is another product's: GitHub lets a deploy key into one repository only", p.DeployKey)
		case strings.HasPrefix(p.Box+"-", centralTrial.NamePrefix):
			return fmt.Errorf("product.box %q is a trial's name: %s begins one", p.Box, centralTrial.NamePrefix)
		case !tailnetName.MatchString(p.Tag) || p.Tag == f.Droplet.Tag || p.Tag == f.Droplet.PodTag:
			return fmt.Errorf("product.tag %q is a tailnet tag (tag:name) of its own: not the Droplet's and not the pods'", p.Tag)
		case !filepath.IsLocal(filepath.FromSlash(p.Settings)):
			return fmt.Errorf("product.settings %q must be a path inside the product's repository", p.Settings)
		case !filepath.IsLocal(filepath.FromSlash(p.LogPrefix)):
			return fmt.Errorf("product.log_prefix %q must be a place inside the log store", p.LogPrefix)
		case places[path.Clean(p.LogPrefix)]:
			return fmt.Errorf("product.log_prefix %q is another product's: each product has its own place", p.LogPrefix)
		}
		if c := p.Caretaker; c != nil {
			if err := c.validate(f, "product.caretaker"); err != nil {
				return fmt.Errorf("product %s: %w", p.Repo, err)
			}
		}
		repos[strings.ToLower(p.Repo)], boxes[p.Box], places[path.Clean(p.LogPrefix)], deployKeys[path.Clean(p.DeployKey)] = true, true, true, true
	}
	return nil
}

// shadowed is a box of boxes that the tailnet lookup could not tell from name, "" when there is none.
func shadowed(boxes map[string]bool, name string) string {
	for other := range boxes {
		if tailnet.Shadows(name, other) || tailnet.Shadows(other, name) {
			return other
		}
	}
	return ""
}

// dots is a path segment that names no folder of its own.
func dots(segment string) bool { return segment == "." || segment == ".." }

func (f *BoxFile) validateReview() error {
	seen, products, deployKeys := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, p := range f.Products {
		products[strings.ToLower(p.Repo)], deployKeys[path.Clean(p.DeployKey)] = true, true
	}
	sent := func(key, name string) error {
		if name != "" && !slices.Contains(f.Secrets.Box, name) {
			return fmt.Errorf("%s %q is not in secrets.box: the box would never be sent it", key, name)
		}
		return nil
	}
	if err := sent("review.model_key_secret", f.Review.ModelKeySecret); err != nil {
		return err
	}
	for _, r := range f.Review.Repos {
		if err := sent("review.repo.model_key_secret", r.ModelKeySecret); err != nil {
			return err
		}
		switch {
		case !ownerName.MatchString(r.Name):
			return fmt.Errorf("review.repo.name %q is not owner/name", r.Name)
		case seen[strings.ToLower(r.Name)]:
			return fmt.Errorf("review.repo.name %q is given twice", r.Name)
		case r.TemplateFrom != "" && !ownerName.MatchString(r.TemplateFrom):
			return fmt.Errorf("review.repo.template_from %q is not owner/name", r.TemplateFrom)
		case !filepath.IsLocal(filepath.FromSlash(r.Config)) || !filepath.IsLocal(filepath.FromSlash(r.Template)):
			return fmt.Errorf("review.repo %q: config and template are paths inside a repository", r.Name)
		case r.DeployKey == "":
		case products[strings.ToLower(r.Name)]:
			return fmt.Errorf("review.repo %q is a product's repository: it is read with the product's deploy_key, so it names none", r.Name)
		case !filepath.IsLocal(filepath.FromSlash(r.DeployKey)):
			return fmt.Errorf("review.repo.deploy_key %q must be a path inside the user's home", r.DeployKey)
		case deployKeys[path.Clean(r.DeployKey)]:
			return fmt.Errorf("review.repo.deploy_key %q is another repository's: GitHub lets a deploy key into one repository only", r.DeployKey)
		}
		seen[strings.ToLower(r.Name)] = true
		if r.DeployKey != "" {
			deployKeys[path.Clean(r.DeployKey)] = true
		}
	}
	return nil
}

// nonEmpty refuses an empty text, list or number that the file spells out, by the key's name. An optional key may be empty.
func nonEmpty(v reflect.Value, key []string) error {
	typ := v.Type()
	for i := 0; i < typ.NumField(); i++ {
		field, value := typ.Field(i), v.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		k := append(append([]string{}, key...), name)
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				continue
			}
			value = value.Elem()
		}
		switch {
		case value.Type() == reflect.TypeFor[[]config.Target](): // the machine file's own form, held by dev-pod's check
		case value.Kind() == reflect.Struct:
			if err := nonEmpty(value, k); err != nil {
				return err
			}
		case value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.Struct:
			if value.Len() == 0 && field.Tag.Get("optional") != "true" {
				return fmt.Errorf("%s is empty", strings.Join(k, "."))
			}
			for j := 0; j < value.Len(); j++ {
				if err := nonEmpty(value.Index(j), k); err != nil {
					return err
				}
			}
		case field.Tag.Get("optional") == "true":
		case value.Kind() == reflect.String && strings.TrimSpace(value.String()) == "",
			value.Kind() == reflect.Slice && value.Len() == 0,
			value.CanInt() && value.Int() <= 0:
			return fmt.Errorf("%s is empty", strings.Join(k, "."))
		}
	}
	return nil
}
