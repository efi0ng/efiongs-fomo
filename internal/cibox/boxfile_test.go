package cibox_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/poolfile"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// A box file that names a Factory constant, a key nobody has, or lacks or misuses a required one is refused by that key's name; a product's settings file
// (its product box's) still loads keys a box file refuses.
func TestABoxFileRefusesByNameAConstantAnUnknownAMissingOrAnUnsafeKey(t *testing.T) {
	change := func(old, new string) string { return strings.Replace(boxtest.CentralText, old, new, 1) }
	for name, c := range map[string]struct{ text, want string }{
		"a constant table":  {boxtest.CentralText + "[users]\ndaemon = \"ci\"\n", "users is a Factory constant"},
		"a constant list":   {boxtest.CentralText + "[[job]]\nname = \"x\"\n", "job is a Factory constant"},
		"a constant key":    {change("[droplet]", "[droplet]\nhost_key = \"k\""), "droplet.host_key is a Factory constant"},
		"unknown":           {change("[droplet]", "[droplet]\ncolour = \"red\""), "unknown key droplet.colour"},
		"missing":           {change("pod_tag = \"tag:example-pod\"\n", ""), "droplet.pod_tag is missing"},
		"missing in list":   {change("box = \"example-product\"\n", ""), "product.box is empty"},
		"no product":        {change("[[product]]\nrepo = \"acme/project\"\nbox = \"example-product\"\ntag = \"tag:example-product\"\nsettings = \"tools/box/product.toml\"\n", ""), "product is missing"},
		"a shared tag":      {change("tag = \"tag:example-product\"", "tag = \"tag:example-factory\""), "product.tag"},
		"the box's name":    {change("box = \"example-product\"", "box = \"example-factory\""), "product.box \"example-factory\" is already a box"},
		"a second machine":  {change("box = \"example-product\"", "box = \"example-factory-1\""), "cannot be told from the box \"example-factory\""},
		"a trial's name":    {change("name = \"example-factory\"", "name = \"factory-trial-a\""), "droplet.name \"factory-trial-a\" is a trial's name"},
		"app id not sent":   {change("client_id_secret = \"APP_CLIENT_ID\"", "client_id_secret = \"OTHER_ID\""), "app.client_id_secret \"OTHER_ID\" is not in secrets.box"},
		"one pod secret":    {change("\"POD_OAUTH_ID\", ", ""), "secrets.pod_oauth"},
		"no pod image":      {change("image = \"registry.example/test:1\"\n", ""), "pods.image is missing"},
		"a broken image":    {change("registry.example/dev:1", "dev image"), "pods.dev_image"},
		"a free pod":        {change("max_price_per_hour = 1.10", "max_price_per_hour = 0"), "pods.max_price_per_hour"},
		"a CPU price of 0":  {change("max_pods = 6", "max_pods = 6\ncpu_max_price_per_hour = 0"), "pods.cpu_max_price_per_hour"},
		"a count of 0":      {change("max_pods = 6", "max_pods = 6\nkeep_free = 0"), "pods.keep_free"},
		"too few pods":      {change("max_pods = 6", "max_pods = 3"), "keep_free must leave room"},
		"a key not sent":    {change("key_secret = \"RUNPOD_API_KEY_FOR_POOL\"", "key_secret = \"OTHER_KEY\""), "pods.provider.key_secret \"OTHER_KEY\" is not in secrets.box"},
		"a repo of dots":    {change("repo = \"acme/project\"", "repo = \"acme/..\""), "product.repo"},
		"one log place":     {change("[[review.repo]]", "[[product]]\nrepo = \"acme/two\"\nbox = \"two\"\ntag = \"tag:two\"\nsettings = \"b.toml\"\ndeploy_key = \".ssh/two\"\n\n[[review.repo]]"), "product.log_prefix \".\" is another product's"},
		"one deploy key":    {change("[[review.repo]]", "[[product]]\nrepo = \"acme/two\"\nbox = \"two\"\ntag = \"tag:two\"\nsettings = \"b.toml\"\nlog_prefix = \"two\"\n\n[[review.repo]]"), "GitHub lets a deploy key into one repository only"},
		"a product's twice": {change("name = \"acme/factory\"", "name = \"acme/project\"\ndeploy_key = \".ssh/again\""), "is read with the product's deploy_key"},
		"a key of two":      {change("name = \"acme/factory\"", "name = \"acme/factory\"\ndeploy_key = \".ssh/efiongs-fomo-ci-deploy\""), "GitHub lets a deploy key into one repository only"},
		"a caretaker's id":  {strings.Replace(boxtest.CentralCaretakerText(), "\"CARETAKER_CLIENT_ID\", ", "", 1), "client_id_secret \"CARETAKER_CLIENT_ID\" is not in secrets.box"},
		"the App's key":     {strings.Replace(boxtest.CentralCaretakerText(), "key_file_secret = \"CARETAKER_KEY_FILE\"", "key_file_secret = \"APP_KEY_FILE\"", 1), "names another App's key file"},
		"a repo's twice":    {boxtest.CentralText + repositoryTable + repositoryTable, "repository \"acme/own\": is named twice"},
		"a repo's image":    {boxtest.CentralText + strings.Replace(repositoryTable, "registry.example/own:1", "an image", 1), "repository \"acme/own\": image"},
		"a repo's login":    {boxtest.CentralText + repositoryTable + "dev_registry_id = \"c\"\n", "dev_registry_id needs a dev_image"},
		"a repo's CPU":      {boxtest.CentralText + repositoryTable + "review_cpu = true\n", "repository \"acme/own\": review_cpu needs CPU pods"},
	} {
		if _, err := cibox.ParseBoxFile(c.text, "central.toml"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one naming %q", name, err, c.want)
		}
	}
	// [services] is a Factory constant in a box file, and the product's own in its product box's settings.
	central := boxtest.Central(t)
	product := central.ProductBoxOf(central.Central.Products[0])
	if err := product.ReadProduct(boxtest.ProductFactoryToml, boxtest.ProductSettings); err != nil || product.Services.ProvisionScript != "tools/box/provision.sh" {
		t.Errorf("a product's settings file with those keys: %v, %q", err, product.Services.ProvisionScript)
	}
}

// --box names the box file whatever this computer's ci-box file says; without it that file names it.
func TestTheBoxFlagWinsOverTheMachineFile(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	open := func(given string) string {
		t.Helper()
		box, err := cibox.Open(given)
		if err != nil {
			t.Fatal(err)
		}
		return box.Droplet.Name
	}
	named := writeFile(t, filepath.Join(home, "named.toml"), boxtest.CentralText)
	other := writeFile(t, filepath.Join(home, "other.toml"), strings.Replace(boxtest.CentralText, "name = \"example-factory\"", "name = \"example-other\"", 1))
	machine, err := cibox.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, machine, "box_file = '"+named+"'\n")
	if got := open(""); got != "example-factory" {
		t.Errorf("the ci-box file's box: %s", got)
	}
	if got := open(other); got != "example-other" {
		t.Errorf("--box: %s", got)
	}
}

// writeFile writes text at path, its folder made first, and gives the path.
func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The [dev_pod] part of a box file is optional and refused by its key when it cannot work: a path outside the local folder, a paid key with no file to name it,
// a file name the Factory gives itself, or a Claude token with no model.
func TestTheDevPodPartIsOptionalAndRefusedByItsKey(t *testing.T) {
	cases := map[string]struct{ table, want string }{
		"none":               {"", ""},
		"whole":              {"[dev_pod]\nmodel = \"m\"\npaid_key = \"K\"\npaid_key_file = \"s\"\nclaude_token_file = \"a/b.json\"\n[dev_pod.files]\ns = \"a/s.env\"\n", ""},
		"outside the folder": {"[dev_pod]\nextra_file = \"../x.toml\"\n", "dev_pod.extra_file"},
		"paid key alone":     {"[dev_pod]\npaid_key = \"K\"\n", "go together"},
		"unknown file":       {"[dev_pod]\npaid_key = \"K\"\npaid_key_file = \"s\"\n", "not a name in dev_pod.files"},
		"the app key's name": {"[dev_pod.files]\napp_key = \"x\"\n", "dev_pod.files.app_key"},
		"token, no model":    {"[dev_pod]\nclaude_token_file = \"a.json\"\n", "dev_pod.model is needed"},
		"unknown key":        {"[dev_pod]\nnote = \"x\"\n", "unknown key dev_pod.note"},
		"a target":           {"[[dev_pod.targets]]\nname = \"a\"\n[[dev_pod.targets.secret_files]]\nfile = \"/a\"\n", ""},
		"a target's key":     {"[[dev_pod.targets]]\nname = \"a\"\nnote = \"x\"\n", "unknown key dev_pod.targets.note"},
	}
	for name, c := range cases {
		_, err := cibox.ParseBoxFile(boxtest.CentralText+"\n"+c.table, "central.toml")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one naming %q", name, err, c.want)
		}
	}
}

// The committed example box file loads with the Factory's values, and the pool settings a central start uses are a pool file the pool reads, a trial's too.
func TestTheExampleBoxFileMakesABoxWithTheFactorysValues(t *testing.T) {
	text, err := os.ReadFile("../../cmd/ci-box/box.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	box, err := cibox.CentralBox(string(text), "box.example.toml", "")
	if err != nil {
		t.Fatal(err)
	}
	if box.Users.Daemon != "factory" || box.Landing.ScopeCommand != nil || box.Landing.BotEmail != "1+example-landing[bot]@users.noreply.github.com" ||
		box.Droplet.Size != "s-1vcpu-1gb" || box.Droplet.SwapGB != 2 || box.Central.Products[0].Box != "example-product-box" {
		t.Errorf("box %+v, landing %+v", box.Droplet, box.Landing)
	}
	template, err := box.PoolTemplate()
	if err != nil {
		t.Fatal(err)
	}
	trial, err := poolfile.Trial(template, box.Trial, "factory-trial-t1")
	if err != nil {
		t.Fatal(err)
	}
	for name, settings := range map[string]string{"live": template, "trial": trial} {
		filled, err := poolfile.Fill(settings, []string{"TAILNET_IP", "CREDENTIALS_FILE", "AGENT_PUBLIC_KEY"},
			map[string]string{"TAILNET_IP": "100.64.0.1", "CREDENTIALS_FILE": "/etc/pod-pool/pool.json", "AGENT_PUBLIC_KEY": "ssh-ed25519 AAAA agent"})
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "pod-pool.toml")
		if err := os.WriteFile(file, []byte(filled), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := pool.LoadConfig(file)
		if err == nil {
			err = c.Rental.Validate()
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

const repositoryTable = "[[pods.repository]]\nname = \"acme/own\"\nimage = \"registry.example/own:1\"\n"

// The pool file a refresh writes keeps the repositories, as the pool reads them.
func TestTheRefreshedPoolFileKeepsTheRepositories(t *testing.T) {
	text := strings.Replace(boxtest.CentralText, "max_pods = 6", "max_pods = 6\ncpu_max_price_per_hour = 0.2", 1) + repositoryTable +
		"dev_image = \"registry.example/own-dev:1\"\ndev_registry_id = \"cred\"\nreview_cpu = true\n" + strings.Replace(repositoryTable, "acme/own", "acme/two", 1)
	box, err := cibox.CentralBox(text, "central.toml", "")
	if err != nil {
		t.Fatal(err)
	}
	old := pool.Config{Broker: pool.Broker{URL: "nats://100.64.0.1:4222"}, Rental: &pool.Rental{PublicKeys: []string{"ssh-ed25519 AAAA agent"}}}
	refreshed, err := box.RefreshedPool(old)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "pod-pool.toml")
	if err := os.WriteFile(file, []byte(refreshed), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := pool.LoadConfig(file)
	want := []pool.Repository{{Name: "acme/own", Image: "registry.example/own:1", DevImage: "registry.example/own-dev:1", DevRegistryID: "cred", ReviewCPU: true},
		{Name: "acme/two", Image: "registry.example/own:1"}}
	if err != nil || !slices.Equal(c.Repositories, want) {
		t.Errorf("%v\n%s", err, refreshed)
	}
}
