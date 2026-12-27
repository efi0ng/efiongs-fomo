package target

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// SetupRequest is one account to set up: the products named (every product of the target's entry when none), and the ways out of
// the caller's process that the parts need.
type SetupRequest struct {
	Config config.Config
	Remote Remote
	// Products are the products to clone and run the hooks of; the settings and the git sign-in always cover every product of the
	// entry.
	Products []Product
	// Install says where the tools and the Factory's programs come from; its Remote is the request's.
	Install InstallRequest
	// CallerOrigin is the "owner/name" of the caller's own origin for a repository, "" when it has none for it.
	CallerOrigin func(ctx context.Context, repo string) string
	// CloneToken is a read-only token for one repository ("owner/name"), made on the caller's side; nil or "" is an anonymous clone.
	CloneToken   func(ctx context.Context, repo string) (string, error)
	CloneBaseURL string
	// Login puts the logins of a harness's session on the target (target.Login). ClaudeMissing says why Claude's token is not
	// there to send, "" when it is.
	Login         func(ctx context.Context, harness string) ([]string, error)
	ClaudeMissing string
	// Sessions are the programs whose running session stops an install (the harnesses' when empty).
	Sessions []string
	// HookLimit is how long a hook may run (HookLimit when 0); Out shows a hook's output as it comes; Say is every other line.
	HookLimit time.Duration
	Out       io.Writer
	Say       func(string)
}

// SetupResult is what a set-up changed and what failed without stopping it: a line each, naming the product or the login.
type SetupResult struct {
	Changes int
	Failed  []string
}

// Setup sets an account up for agent sessions, changing only what differs: the check of the account, the installs, the clones,
// the Factory's package in each clone that asks for it, the git sign-in, the logins, the harness settings, each product's setup
// hook, then the Factory's git hooks in each clone that asks for them. Every refusal comes before the first change. A clone or hook that fails stops that product only, a refused login is a
// failure named at the end, and a failed install stops the command.
func Setup(ctx context.Context, q SetupRequest) (SetupResult, error) {
	var res SetupResult
	var repos []string
	for _, p := range q.Products {
		repos = append(repos, p.Repo)
	}
	var err error
	if q.Remote.Target, err = q.Remote.Target.WithProducts(repos); err != nil {
		return res, err
	}
	products, err := q.chosen()
	if err != nil {
		return res, err
	}
	q.Install.Remote = q.Remote
	l, err := q.layout()
	if err != nil {
		return res, err
	}
	if err := q.prerequisites(ctx); err != nil {
		return res, err
	}
	addresses, err := q.addresses(ctx, products)
	if err != nil {
		return res, err
	}
	due, err := PlanInstalls(ctx, q.Install, NeedsYouSource(q.Remote.Target))
	if err != nil {
		return res, err
	}
	if !due.Empty() {
		running, err := runningNamed(ctx, q.Remote, q.sessionPrograms())
		if err != nil {
			return res, err
		}
		if len(running) > 0 {
			return res, fmt.Errorf("an install is due (%s) while a Claude Code or OpenCode session of the account runs: %s; nothing was changed, set up again once it has ended",
				strings.Join(due.Lines(), "; "), strings.Join(running, ", "))
		}
	}

	change := func(line string) {
		res.Changes++
		q.Say(line)
	}
	if !due.Empty() {
		if err := Install(ctx, q.Install, due, change); err != nil {
			return res, err
		}
	}
	if err := CheckHarnesses(ctx, q.Install); err != nil {
		return res, err
	}
	if err := q.hostFile(ctx, l, change); err != nil {
		return res, err
	}
	failed := map[string]bool{}
	fail := func(who, why string) {
		res.Failed = append(res.Failed, who+": "+why)
		failed[who] = true
	}
	for _, p := range products {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := q.cloneAndPlace(ctx, l, p, addresses[p.Repo], change); err != nil {
			fail(p.Repo, err.Error())
		}
	}
	all := q.entryClones()
	line, err := SignIn(ctx, SignInRequest{Run: q.Remote, Windows: l.win(), Clones: all})
	if err != nil {
		return res, err
	}
	for _, s := range line {
		if strings.HasSuffix(s, "nothing changed") {
			q.Say(s)
		} else {
			change(s)
		}
	}
	q.logins(ctx, fail)
	if err := q.settings(ctx, l, change); err != nil {
		fail("harness settings", err.Error())
	}
	for _, p := range products {
		if failed[p.Repo] {
			continue
		}
		if err := RunHook(ctx, HookRequest{Remote: q.Remote, Pins: q.Install.Pins, Dir: q.Remote.Target.Products[p.Repo], Limit: q.HookLimit, Out: q.Out}); err != nil {
			fail(p.Repo, err.Error())
		}
	}
	for _, p := range products { // after every setup hook: one may set or remove a git setting another's clone reads
		if failed[p.Repo] {
			continue
		}
		if err := q.hooksOn(ctx, l, p, change); err != nil {
			fail(p.Repo, err.Error())
		}
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	switch res.Changes {
	case 0:
		q.Say("nothing changed")
	case 1:
		q.Say("1 change")
	default:
		q.Say(fmt.Sprintf("%d changes", res.Changes))
	}
	return res, nil
}

// hostFile makes the account a Factory host, in the account's own place and by its own fomo-agents (so the file is the account's, in
// the account's system's form, and the account's own `host set` can change it): its package release is then the Factory's range, whatever
// a product's [agents] package says. A choice the account already made stands. A failure stops the set-up, which would otherwise
// place whatever a product asks for.
func (q SetupRequest) hostFile(ctx context.Context, l layout, change func(string)) error {
	script := l.pathLines() + "\nfomo-agents host set --keep"
	if l.win() {
		script += "\nexit $LASTEXITCODE"
	}
	out, err := q.Remote.Run(ctx, script, nil)
	if err != nil {
		return fmt.Errorf("the account could not be made a Factory host (%v)", err)
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "host: kept "):
			q.Say(line)
		case strings.HasPrefix(line, "host: "):
			change(line)
		}
	}
	return nil
}

func (q SetupRequest) sessionPrograms() []string {
	if len(q.Sessions) > 0 {
		return q.Sessions
	}
	return sessionPrograms
}

// chosen are the products to set up, in the entry's fixed order: every product of the entry when none is named. Setup has given a
// named product the entry does not list its default folder (config.Target.ProductDir).
func (q SetupRequest) chosen() ([]Product, error) {
	t := q.Remote.Target
	named := map[string]bool{}
	for _, p := range q.Products {
		named[p.Repo] = true
	}
	var out []Product
	for _, repo := range t.ProductOrder() {
		if len(q.Products) == 0 || named[repo] {
			out = append(out, Product{repo, RootDir})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the target %s's entry has no products", t.Name)
	}
	return out, nil
}

// prerequisites names what the target lacks that the set-up runs: PowerShell 7 on Windows, and git.
func (q SetupRequest) prerequisites(ctx context.Context) error {
	r := q.Remote
	var missing []string
	if r.Target.Windows() {
		rc, err := r.Exec(ctx, `pwsh -NoProfile -NonInteractive -Command "exit 0"`, nil, io.Discard)
		if err != nil {
			return q.unreachable(err)
		}
		if rc != 0 {
			return fmt.Errorf("PowerShell 7 (pwsh) is missing on the target %s; install it first: nothing was changed", r.Target.Name)
		}
	}
	script := "command -v git >/dev/null 2>&1 || echo git"
	if r.Target.Windows() {
		script = "if (-not (Get-Command git -CommandType Application -ErrorAction SilentlyContinue)) { 'git' }"
	}
	out, err := r.Run(ctx, script, nil)
	if err != nil {
		return q.unreachable(err)
	}
	if strings.TrimSpace(out) != "" {
		missing = append(missing, "git")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s is missing on the target %s; install it first: nothing was changed", strings.Join(missing, " and "), r.Target.Name)
	}
	return nil
}

func (q SetupRequest) unreachable(err error) error {
	return fmt.Errorf("the target %s could not be asked (%v)", q.Remote.Target.Name, hostKeyWords(err, q.Remote.Target.Name))
}

// addresses are the GitHub addresses of the clones: the target's clone_from, the project's, else the caller's own origin for the
// repository. A missing clone with none is refused; a clone that is there with none is fetched as it is (the account's helper).
// A clone that is there needs its address too, for the token of its fetch: the account's helper cannot answer before the
// product's setup hook has written the App settings, and that hook runs after the clone.
func (q SetupRequest) addresses(ctx context.Context, products []Product) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range products {
		dir := q.Remote.Target.Products[p.Repo]
		have, err := CloneRequest{Run: q.Remote, Windows: q.Remote.Target.Windows(), Dir: dir}.exists(ctx)
		if err != nil {
			return nil, q.unreachable(err)
		}
		addr := q.Remote.Target.CloneFrom[p.Repo]
		if addr == "" {
			addr = q.Config.CloneFrom[p.Repo]
		}
		if addr == "" && q.CallerOrigin != nil {
			addr = q.CallerOrigin(ctx, p.Repo)
		}
		if addr == "" && have {
			continue
		}
		if addr == "" {
			return nil, fmt.Errorf("the clone of %s is missing on the target %s and nothing says where it comes from: give clone_from for it (nothing was changed)", p.Repo, q.Remote.Target.Name)
		}
		out[p.Repo] = addr
	}
	return out, nil
}

// cloneAndPlace makes or moves forward a product's clone and places the Factory's package in it when its factory.toml has an
// [agents] table.
func (q SetupRequest) cloneAndPlace(ctx context.Context, l layout, p Product, address string, change func(string)) error {
	dir := q.Remote.Target.Products[p.Repo]
	label := address
	if label == "" {
		label = p.Repo
	}
	token := ""
	if address != "" && q.CloneToken != nil {
		var err error
		if token, err = q.CloneToken(ctx, address); err != nil {
			return err
		}
	}
	line, changed, err := CloneChange(ctx, CloneRequest{Run: q.Remote, Windows: l.win(), Repo: label, Dir: dir, BaseURL: q.CloneBaseURL, Token: token})
	if err != nil {
		return err
	}
	if changed {
		change(line)
	} else {
		q.Say(line)
	}
	return q.placePackage(ctx, l, p, dir, change)
}

func (q SetupRequest) placePackage(ctx context.Context, l layout, p Product, dir string, change func(string)) error {
	_, err := placeAgents(ctx, l, dir, p.Repo, change, q.Say)
	return err
}

// placeAgents runs `fomo-agents install` in dir when its factory.toml has an [agents] table, and says whether it has one. A line the
// install reports as placed goes to change, a warning to say, each naming label.
func placeAgents(ctx context.Context, l layout, dir, label string, change, say func(string)) (bool, error) {
	file, text, err := readProject(ctx, l, dir)
	if err != nil {
		return false, err
	}
	has, err := devpod.HasAgentsTable(text)
	if err != nil {
		return false, fmt.Errorf("%s is not valid TOML (%v)", file, err)
	}
	if !has {
		return false, nil
	}
	script := l.pathLines() + "\nfomo-agents install --config " + l.quote(file) + " " + l.quote(dir)
	if l.win() {
		script += "\nexit $LASTEXITCODE"
	}
	out, err := l.r.Run(ctx, script, nil)
	if err != nil {
		return true, fmt.Errorf("the workflow package could not be placed (%v)", err)
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "placed "):
			change("package: " + label + ": " + line)
		case strings.HasPrefix(line, "warning: "):
			say(label + ": " + line)
		}
	}
	return true, nil
}

// readProject is the factory.toml of the clone in dir and its text, "" when the clone has none.
func readProject(ctx context.Context, l layout, dir string) (file, text string, err error) {
	file = l.join(dir, "factory.toml")
	read := "[ ! -f " + podssh.Quote(file) + " ] || cat " + podssh.Quote(file)
	if l.win() {
		read = "if (Test-Path -LiteralPath " + psQuote(file) + ") { Get-Content -Raw -Encoding utf8 -LiteralPath " + psQuote(file) + " }"
	}
	if text, err = l.r.Run(ctx, read, nil); err != nil {
		return file, "", fmt.Errorf("%s could not be read (%v)", file, err)
	}
	return file, text, nil
}

// entryClones are the clone folders of every product of the entry, in the fixed order.
func (q SetupRequest) entryClones() []string {
	var dirs []string
	for _, repo := range q.Remote.Target.ProductOrder() {
		dirs = append(dirs, q.Remote.Target.Products[repo])
	}
	return dirs
}

// logins puts the logins on through OpenCode's, which also sends Claude's token. When the ChatGPT route is refused, Claude's is
// made instead so the secret files and the token still go; each refusal and a missing token is a failure named at the end.
func (q SetupRequest) logins(ctx context.Context, fail func(who, why string)) {
	if q.Login == nil {
		return
	}
	notes, err := q.Login(ctx, "opencode")
	if err != nil {
		fail("ChatGPT login", err.Error())
		notes2, err2 := q.Login(ctx, "claude")
		notes = append(notes, notes2...)
		if err2 != nil {
			fail("Claude login", err2.Error())
			q.sayAll(notes)
			return
		}
	}
	q.sayAll(notes)
	if q.ClaudeMissing != "" {
		fail("Claude token", q.ClaudeMissing)
	}
}

func (q SetupRequest) sayAll(lines []string) {
	for _, n := range lines {
		q.Say(n)
	}
}

// settings writes the harnesses' settings for every clone of the entry that exists, whichever products the run names.
func (q SetupRequest) settings(ctx context.Context, l layout, change func(string)) error {
	var clones []string
	for _, dir := range q.entryClones() {
		have, err := CloneRequest{Run: q.Remote, Windows: l.win(), Dir: dir}.exists(ctx)
		if err != nil {
			return err
		}
		if have {
			clones = append(clones, dir)
		}
	}
	if len(clones) == 0 {
		return errors.New("no product has a clone to write settings for")
	}
	args := []string{"settings"}
	for _, c := range clones {
		args = append(args, "--clone", l.quote(c))
	}
	if tmp := l.tempFolder(); tmp != "" {
		args = append(args, "--temp", l.quote(tmp))
	}
	script := l.pathLines() + "\nfomo-agents " + strings.Join(args, " ")
	if l.win() {
		script += "\nexit $LASTEXITCODE"
	}
	var out bytes.Buffer
	rc, err := q.Remote.Stream(ctx, script, nil, &out)
	if err == nil && rc != 0 {
		err = fmt.Errorf("exit %d: %s", rc, tail(out.String()))
	}
	if err != nil {
		return fmt.Errorf("the harness settings could not be written (%v)", err)
	}
	for _, line := range strings.Split(strings.ReplaceAll(out.String(), "\r", ""), "\n") {
		if strings.HasPrefix(line, "changed ") {
			change("settings: " + line)
		}
	}
	return nil
}
