package cibox

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// Box is a Droplet's facts: a product's settings file and the `[landing]` table beside it, or a central Droplet's box
// file and the Factory's own values.
type Box struct {
	Settings
	Landing landing.Settings
	// Root is the project's folder, the one that holds the factory.toml.
	Root string
	// Central is the box file of a central Droplet; nil for a product's one box and a product box.
	Central *BoxFile
	// Product is what a product box has besides its settings; nil for any other box.
	Product *ProductBox
}

// FactorySetUp says the Factory's own release sets the box up, not a product's script from its clone: a central Droplet
// and a product box.
func (b *Box) FactorySetUp() bool { return b.Central != nil || b.Product != nil }

// Load finds the project's factory.toml from dir upward (or takes file when given), reads the settings file its
// `[ci_box]` table names and the `[landing]` table beside it. Anything unknown, missing or unusable is refused by name.
func Load(file, dir string) (*Box, error) {
	factory, err := agentconf.Find(file, dir)
	if err != nil {
		return nil, err
	}
	var doc struct {
		// DevBot and DevBotID are the project's session bot, kept once in the factory.toml.
		DevBot   any `toml:"dev_bot"`
		DevBotID any `toml:"dev_bot_id"`
		CIBox    *struct {
			Settings string `toml:"settings"`
		} `toml:"ci_box"`
	}
	if _, err := toml.DecodeFile(factory, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", factory, err)
	}
	if doc.CIBox == nil || doc.CIBox.Settings == "" {
		return nil, fmt.Errorf("%s has no [ci_box] settings", factory)
	}
	if !filepath.IsLocal(filepath.FromSlash(doc.CIBox.Settings)) {
		return nil, fmt.Errorf("%s: ci_box.settings is a path from the project's folder, inside it", factory)
	}
	root := filepath.Dir(factory)
	settingsFile := filepath.Join(root, filepath.FromSlash(doc.CIBox.Settings))
	text, err := os.ReadFile(settingsFile)
	if err != nil {
		return nil, fmt.Errorf("the settings file %s cannot be read: %w", settingsFile, err)
	}
	s, err := Parse(string(text), settingsFile)
	if err != nil {
		return nil, err
	}
	if err := s.Daemon.fillDevBot(doc.DevBot, doc.DevBotID, factory); err != nil {
		return nil, fmt.Errorf("%s: %w", settingsFile, err)
	}
	l, err := landing.Load(root)
	if err != nil {
		return nil, err
	}
	if err := s.checkAuditBound(root); err != nil {
		return nil, fmt.Errorf("%s: %w", settingsFile, err)
	}
	return &Box{Settings: s, Landing: l, Root: root}, nil
}

// fillDevBot gives the session bot's login and commit email, when the settings file leaves them out, from the factory.toml's own: the email is GitHub's
// noreply form of the bot's id and login. The factory.toml's values are read only when needed, and nothing is guessed: a blank value, a login the
// settings name without its email, or a value neither file gives is refused by name.
func (d *Daemon) fillDevBot(login, id any, factory string) error {
	for key, v := range map[string]string{"daemon.dev_bot": d.DevBot, "daemon.dev_email": d.DevEmail} {
		if v != "" && strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is blank", key)
		}
	}
	if d.DevBot != "" {
		if d.DevEmail == "" {
			return errors.New("daemon.dev_email is missing: the settings name dev_bot, so they name its email too")
		}
		return nil
	}
	name, ok := login.(string)
	if !ok || strings.TrimSpace(name) == "" {
		return fmt.Errorf("daemon.dev_bot is missing, and %s has no dev_bot", factory)
	}
	d.DevBot = name
	if d.DevEmail != "" {
		return nil
	}
	n, ok := id.(int64)
	if !ok || n <= 0 {
		return fmt.Errorf("daemon.dev_email is missing, and %s has no dev_bot_id", factory)
	}
	d.DevEmail = fmt.Sprintf("%d+%s@users.noreply.github.com", n, d.DevBot)
	return nil
}

// Parse reads the settings text, which source names in a refusal.
func Parse(text, source string) (Settings, error) {
	var s Settings
	md, err := tomlstrict.DecodeMeta(text, source, &s)
	if err != nil {
		return Settings{}, err
	}
	if s, err = s.withDefaults(md); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", source, err)
	}
	if err := s.validate(); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", source, err)
	}
	return s, nil
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func (s Settings) validate() error {
	if err := nonEmpty(reflect.ValueOf(s), nil); err != nil {
		return err
	}
	if len(s.Secrets.PodOAuth) != 2 { // the log store's settings on the box name both
		return errors.New("secrets.pod_oauth names two settings: the client's id and its secret")
	}
	if !hostName.MatchString(s.Droplet.Name) {
		return fmt.Errorf("droplet.name %q is not a host name (lower-case letters, digits and -)", s.Droplet.Name)
	}
	boxPaths := map[string]string{"programs.dir": s.Programs.Dir, "pool.dir": s.Pool.Dir, "users.broker_home": s.Users.BrokerHome, "users.scope_home": s.Users.ScopeHome, "users.sudoers": s.Users.Sudoers}
	for k, v := range pathFields("folders", reflect.ValueOf(s.Folders)) {
		if v != "" || k != "folders.credentials" { // the one optional folder
			boxPaths[k] = v
		}
	}
	if p := s.Pages; p != nil {
		for k, v := range map[string]string{"pages.home": p.Home, "pages.root": p.Root, "pages.config_dir": p.ConfigDir, "pages.socket_dir": p.SocketDir, "pages.tools_dir": p.ToolsDir} {
			boxPaths[k] = v
		}
	}
	for key, p := range boxPaths {
		if !path.IsAbs(p) || path.Clean(p) != p {
			return fmt.Errorf("%s %q must be a clean absolute path on the box", key, p)
		}
	}
	for key, p := range map[string]string{"pool.template": s.Pool.Template, "services.provision_script": s.Services.ProvisionScript, "pc.cistore_config": s.PC.CistoreConfig, "pc.settings_file": s.PC.SettingsFile, "pc.deploy_key_file": s.PC.DeployKeyFile, "daemon.review_repos": s.Daemon.ReviewRepos} {
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return fmt.Errorf("%s %q must be a path inside the project (pc.settings_file: inside the local folder; pc.deploy_key_file: inside the user's home)", key, p)
		}
	}
	if err := s.DevPod.validate(); err != nil {
		return err
	}
	if s.Pool.BrokerPort < 1 || s.Pool.BrokerPort > 65535 {
		return fmt.Errorf("pool.broker_port %d is not a port", s.Pool.BrokerPort)
	}
	if err := s.validateJobs(); err != nil {
		return err
	}
	return s.Trial.validate(s.Droplet.Name)
}

func (t Trial) validate(live string) error {
	prefixes := map[string]string{"trial.name_prefix": t.NamePrefix, "trial.pod_prefix": t.PodPrefix, "trial.dev_prefix": t.DevPrefix, "trial.landing_prefix": t.LandingPrefix}
	for key, p := range prefixes {
		if !strings.HasSuffix(p, "-") {
			return fmt.Errorf("%s %q must end in -", key, p)
		}
		for other, q := range prefixes {
			if key < other && (strings.HasPrefix(p, q) || strings.HasPrefix(q, p)) {
				return fmt.Errorf("%s and %s must not begin each other", key, other)
			}
		}
	}
	if strings.HasPrefix(live+"-", t.NamePrefix) {
		return fmt.Errorf("trial.name_prefix %q would name the live Droplet %q a trial", t.NamePrefix, live)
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

// pathFields are a struct's text fields by key.
func pathFields(table string, v reflect.Value) map[string]string {
	out := map[string]string{}
	for i := 0; i < v.NumField(); i++ {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("toml"), ",")
		out[table+"."+name] = v.Field(i).String()
	}
	return out
}

// CistoreConfigPath is the project's file of the log store's key names, on this computer.
func (b *Box) CistoreConfigPath() string {
	return filepath.Join(b.Root, filepath.FromSlash(b.PC.CistoreConfig))
}

func (s Settings) validateJobs() error {
	seen := map[string]bool{}
	kinds := map[string]bool{}
	for _, j := range s.Jobs {
		switch j.Kind {
		case JobTest, JobSuite, JobReview, JobDownloads, JobMapCaretaker:
		default:
			return fmt.Errorf("job.kind %q of %q is not one of test, suite, review, downloads-check, map-caretaker", j.Kind, j.Name)
		}
		if seen[j.Name] {
			return fmt.Errorf("job.name %q is given twice", j.Name)
		}
		seen[j.Name], kinds[j.Kind] = true, true
	}
	for _, kind := range []string{JobTest, JobReview} { // the daemon starts a project's tests and answers its reviews
		if !kinds[kind] {
			return fmt.Errorf("job: no job of kind %q", kind)
		}
	}
	for _, sw := range s.Sweeps {
		if !seen[sw.Job] {
			return fmt.Errorf("sweep.job %q of %q is not a job.name", sw.Job, sw.Name)
		}
		if (sw.Task == daemon.TaskAudit) != s.isKind(sw.Job, JobMapCaretaker) {
			return fmt.Errorf("sweep %q: task %q and a job of kind %s go together (job %q)", sw.Name, sw.Task, JobMapCaretaker, sw.Job)
		}
	}
	return s.validateMapCaretaker(kinds[JobMapCaretaker])
}

// JobOfKind is the name of the first job of the kind: the daemon's own kind for a project's tests, or for its reviews.
func (s Settings) JobOfKind(kind string) string {
	for _, j := range s.Jobs {
		if j.Kind == kind {
			return j.Name
		}
	}
	return ""
}

func (p *DevPod) validate() error {
	if p == nil {
		return nil
	}
	local := map[string]string{"dev_pod.extra_file": p.ExtraFile, "dev_pod.claude_token_file": p.ClaudeTokenFile}
	for name, f := range p.Files {
		if name == AppKeyEntry {
			return fmt.Errorf("dev_pod.files.%s is the GitHub App's key file, which the computer's own setting names", AppKeyEntry)
		}
		local["dev_pod.files."+name] = f
	}
	for key, f := range local {
		if f != "" && !filepath.IsLocal(filepath.FromSlash(f)) {
			return fmt.Errorf("%s %q must be a path inside the user's local folder", key, f)
		}
	}
	if (p.AppKeyFrom == "") != (p.AppKeySetting == "") {
		return errors.New("dev_pod.app_key_from and dev_pod.app_key_setting go together")
	}
	if _, ok := p.Files[p.AppKeyFrom]; p.AppKeyFrom != "" && !ok {
		return fmt.Errorf("dev_pod.app_key_from %q is not a name in dev_pod.files", p.AppKeyFrom)
	}
	if (p.PaidKey == "") != (p.PaidKeyFile == "") {
		return errors.New("dev_pod.paid_key and dev_pod.paid_key_file go together")
	}
	if _, ok := p.Files[p.PaidKeyFile]; p.PaidKeyFile != "" && !ok {
		return fmt.Errorf("dev_pod.paid_key_file %q is not a name in dev_pod.files", p.PaidKeyFile)
	}
	if (p.ClaudeTokenFile != "" || p.ClaudeTokenField != "") && p.Model == "" {
		return errors.New("dev_pod.model is needed with the Claude token's file")
	}
	return nil
}
