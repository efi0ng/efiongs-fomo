package cibox

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// A product box runs one product's code: the job service and the jobs that run that code, and none of the Factory's
// services. Its name, tag and repository are the box file's; its size, its provisioning script and its jobs' limits are
// the product's own two files; everything else is the Factory's.

const (
	// ProductDir is the product's clone on its box, which its jobs run from. The Factory's release is in CentralAppDir.
	ProductDir = centralHome + "/product"
	// ProductUpdate is the service and timer that keep a product box on the Factory's release.
	ProductUpdate    = "factory-update"
	productScopeHome = "/var/lib/factory-scope"

	// The time limits of a product box's jobs where the product's settings name none.
	defaultTestSeconds  = 3600
	defaultSuiteSeconds = 7200
	defaultCheckSeconds = 1800
	// updateAskSeconds is the job that starts the self-update, which does not wait for it.
	updateAskSeconds = 60
)

// ProductCopy is what a product box knows of itself, which its start writes: root's, beside a central Droplet's BoxCopy.
var ProductCopy = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), "product-box.toml")

var checkName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ProductBox is what a product box has besides its settings: its entry in the box file, its clone and the branch or tag
// that follows, the central broker's address, and the branch the product lands on.
type ProductBox struct {
	Product
	Dir, Branch, Broker, Target string
}

// productSettings is a product box's settings file, the product's own. A key left out takes the Factory's value; any
// other key is refused by name.
type productSettings struct {
	Droplet struct {
		Size   string `toml:"size" optional:"true"`
		Image  string `toml:"image" optional:"true"`
		SwapGB int    `toml:"swap_gb" optional:"true"`
	} `toml:"droplet" optional:"true"`
	Services struct {
		ProvisionScript string `toml:"provision_script"`
	} `toml:"services"`
	Limits struct {
		TestSeconds  int `toml:"test_seconds" optional:"true"`
		SuiteSeconds int `toml:"suite_seconds" optional:"true"`
		CheckSeconds int `toml:"check_seconds" optional:"true"`
	} `toml:"limits" optional:"true"`
}

// ProductNamed is the product of a central Droplet's box file that name names: its box or its repository.
func (b *Box) ProductNamed(name string) (Product, error) {
	if b.Central == nil {
		return Product{}, fmt.Errorf("--product takes a box file, which lists the products")
	}
	var boxes []string
	for _, p := range b.Central.Products {
		if p.Box == name || strings.EqualFold(p.Repo, name) {
			return p, nil
		}
		boxes = append(boxes, p.Box)
	}
	return Product{}, fmt.Errorf("the box file lists no product %q: its product boxes are %s", name, strings.Join(boxes, ", "))
}

// ProductBoxOf is p's box as far as the box file says, which is what `status` and `stop` need: its name, folders and
// services. ReadProduct gives it what the product's own files say.
func (b *Box) ProductBoxOf(p Product) *Box {
	box := productBox(p, b.Root)
	box.Names = b.productNames()
	return box
}

// FactoryProductBox is a product box's folders and services alone, as its self-update knows them: all the Factory's.
func FactoryProductBox() *Box { return productBox(Product{}, CentralAppDir) }

func productBox(p Product, root string) *Box {
	s := Settings{
		Droplet: Droplet{Name: p.Box, Size: defaultSize, Image: defaultImage, SwapGB: defaultSwapGB, Label: "Factory product", HostKey: githubHostKey, Repo: CloneURL(p.Repo)},
		Users:   Users{Daemon: "factory", ScopeHome: productScopeHome, Sudoers: DefaultSudoers},
		Folders: Folders{
			Home: centralHome, App: CentralAppDir, JobsWork: centralHome + "/jobs-work", JobLogs: centralHome + "/job-logs",
			Daemon: centralHome + "/daemon", Bin: centralHome + "/bin", Config: centralHome + "/.config",
		},
		Services: Services{Jobs: "factory-jobs", Memory: "factory-memory", Provision: "factory-provision"},
		Programs: Programs{Dir: "/usr/local/bin"},
		Pool:     Pool{Dir: "/etc/pod-pool", BrokerPort: 4222},
		PC:       PC{Folder: DefaultPCFolder, DeployKeyFile: p.DeployKey},
		Trial:    centralTrial,
	}
	return &Box{Settings: s, Root: root, Product: &ProductBox{Product: p, Dir: ProductDir}}
}

// ReadProduct gives a product box what the product's two files say: factoryToml is its factory.toml, for the [landing]
// table, the branch it lands on and its scheduled checks, and settings its product box's settings file.
func (b *Box) ReadProduct(factoryToml, settings string) error {
	p := b.Product.Product
	source := p.Repo + " " + p.Settings
	var s productSettings
	md, err := tomlstrict.DecodeMeta(LF(settings), source, &s)
	if err != nil {
		return err
	}
	d, l := s.Droplet, s.Limits
	limits := [3]int{defaultTestSeconds, defaultSuiteSeconds, defaultCheckSeconds}
	for _, v := range []struct {
		table, key string
		usable     bool
		use        func()
	}{
		{"droplet", "size", strings.TrimSpace(d.Size) != "", func() { b.Droplet.Size = d.Size }},
		{"droplet", "image", strings.TrimSpace(d.Image) != "", func() { b.Droplet.Image = d.Image }},
		{"droplet", "swap_gb", d.SwapGB > 0, func() { b.Droplet.SwapGB = d.SwapGB }},
		{"limits", "test_seconds", l.TestSeconds > 0, func() { limits[0] = l.TestSeconds }},
		{"limits", "suite_seconds", l.SuiteSeconds > 0, func() { limits[1] = l.SuiteSeconds }},
		{"limits", "check_seconds", l.CheckSeconds > 0, func() { limits[2] = l.CheckSeconds }},
	} {
		if !md.IsDefined(v.table, v.key) {
			continue
		}
		if !v.usable {
			return fmt.Errorf("%s: %s.%s is empty or not above 0", source, v.table, v.key)
		}
		v.use()
	}
	b.Services.ProvisionScript = s.Services.ProvisionScript
	if !filepath.IsLocal(filepath.FromSlash(b.Services.ProvisionScript)) {
		return fmt.Errorf("%s: services.provision_script %q must be a path inside the product's repository", source, b.Services.ProvisionScript)
	}
	source = p.Repo + " factory.toml"
	if b.Landing, err = landing.Parse(factoryToml, source); err != nil {
		return err
	}
	b.jobSettings()
	var doc struct {
		Plan struct {
			Base string `toml:"base"`
		} `toml:"plan"`
		Daemon struct {
			Check []struct {
				Name string `toml:"name"`
			} `toml:"check"`
		} `toml:"daemon"`
	}
	if _, err := toml.Decode(factoryToml, &doc); err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	if b.Product.Target = doc.Plan.Base; b.Product.Target == "" {
		return fmt.Errorf("%s: [plan] base is missing", source)
	}
	b.Jobs = []Job{
		{Name: TestKind(p), Kind: JobTest, TimeLimitSeconds: limits[0]},
		{Name: SuiteKind(p), Kind: JobSuite, TimeLimitSeconds: limits[1]},
		{Name: boxjob.UpdateKind(p.Box), Kind: JobUpdate, TimeLimitSeconds: updateAskSeconds},
	}
	for _, c := range doc.Daemon.Check {
		kind := CheckKind(p, c.Name)
		if !checkName.MatchString(c.Name) || len(kind) > maxKind || slices.ContainsFunc(b.Jobs, func(j Job) bool { return j.Name == kind }) {
			return fmt.Errorf("%s: [[daemon.check]] name %q cannot name a job: lower-case letters, digits and -, once, and %s at most %d characters", source, c.Name, kind, maxKind)
		}
		b.Jobs = append(b.Jobs, Job{Name: kind, Kind: JobCheck + c.Name, TimeLimitSeconds: limits[2]})
	}
	return nil
}

// ProductNote is ProductCopy: what the product box was made from. The key's places are what `box push` writes a changed
// key to.
type ProductNote struct {
	Repo           string `toml:"repo"`
	Box            string `toml:"box"`
	Settings       string `toml:"settings"`
	Branch         string `toml:"branch"`
	Broker         string `toml:"broker"`
	DeployKey      string `toml:"deploy_key"`
	DeployKeyProof string `toml:"deploy_key_proof"`
}

// Note is the text of a product box's ProductCopy.
func (b *Box) Note() (string, error) {
	p := b.Product
	return ProductNote{Repo: p.Repo, Box: p.Box, Settings: p.Settings, Branch: p.Branch, Broker: p.Broker,
		DeployKey: b.Landing.DeployKey, DeployKeyProof: b.Landing.DeployKeyProof}.Text()
}

// Text is the note as ProductCopy holds it.
func (n ProductNote) Text() (string, error) {
	var text bytes.Buffer
	if err := toml.NewEncoder(&text).Encode(n); err != nil {
		return "", fmt.Errorf("%s cannot be written: %w", ProductCopy, err)
	}
	return text.String(), nil
}

// ParseProductNote reads a product box's ProductCopy.
func ParseProductNote(text string) (ProductNote, error) {
	var n ProductNote
	err := tomlstrict.Decode(text, ProductCopy, &n)
	return n, err
}

// OpenProductBox is the product box this machine is, from its ProductCopy and the files of its product's clone; read
// gives a file of the machine.
func OpenProductBox(read func(string) ([]byte, error)) (*Box, error) {
	text, err := read(ProductCopy)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", ProductCopy, err)
	}
	n, err := ParseProductNote(string(text))
	if err != nil {
		return nil, err
	}
	b := productBox(Product{Repo: n.Repo, Box: n.Box, Settings: n.Settings}, CentralAppDir)
	b.Product.Branch, b.Product.Broker = n.Branch, n.Broker
	files := [2]string{}
	for i, file := range []string{"factory.toml", n.Settings} {
		data, err := read(path.Join(ProductDir, file))
		if err != nil {
			return nil, fmt.Errorf("%s of the product's clone cannot be read: %w", file, err)
		}
		files[i] = string(data)
	}
	return b, b.ReadProduct(files[0], files[1])
}
