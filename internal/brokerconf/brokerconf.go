// Package brokerconf writes the pool's nats-server config: accounts that see nothing of each other except the
// services CI exports by name, and a login each with its credentials.
//
//	CI            the pool service and the job service, each on its own login; the only account with JetStream. Each login
//	              reaches its own bucket and nothing of the other's
//	AGENT         calls pods.request, pods.renew, pods.mine and pods.release, and models.login (the owner's ChatGPT login)
//	MONITOR       calls pods.list and cistore.reports (serve's last report of each job and the boxes' health readings);
//	              serves models.login to AGENT only
//	OWNER         the owner's computers (one shared login): send a computer's list of what waits on the owner, read the
//	              merged list, answer and collect answers, on the needs-you service's subjects and nothing else
//	JOBCALLER     calls jobs.start, jobs.get, jobs.list and jobs.stop and nothing else. The agents and the monitor get no
//	              jobs. subject: a job runs as ci, so only ci's own login starts one
//	CISTORE_JOBS  cistore's: its `serve` login, the drivers' login and, through the auth callout, one short-lived user
//	              per job token (see cmd/cistore). Every login above is an auth_user: it never goes through the callout.
//	              A job token's holder also reaches needsyou.pod.<its id>.* (its own list and answers), never the owner's
//	              subjects or another pod's. The driver login also sends the central Droplet's health reading to serve;
//	              no other login here does.
//
// The CI account has three service logins, each reaching only its own bucket: pool, jobs and needsyou. Each product box
// named to the config has an account of its own (box.go).
//
// Each computer of the list (computers.toml) signs in to AGENT, MONITOR, OWNER and the driver's place with keys of its
// own: a user beside the account's login, with the same rights. The config holds their public halves only (keys.go).
package brokerconf

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nats-io/nkeys"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/brokerlogin"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
	"github.com/efi0ng/efiongs-fomo/internal/needsyou"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Files written into the output folder.
const (
	ConfigFile   = "nats-server.conf"
	PoolCred     = "pool.json"
	AgentCred    = "agent.json"
	MonitorCred  = "monitor.json"
	ServeCred    = "serve.json"
	DriverCred   = "driver.json"
	JobsCred     = "jobs.json"      // the job service's login
	CallerCred   = "jobcaller.json" // the login that starts, reads and stops jobs
	NeedsYouCred = "needsyou.json"  // the needs-you service's login
	OwnerCred    = "owner.json"     // the owner's computers' shared login
	// IdleCred is the login the server's own set-up asks the pool with before it changes a list of computers, made where
	// the other logins are keys: a broker with passwords has the monitor's in its config.
	IdleCred = "idle.json"
	// IssuerSeedFile holds the seed of the key that signs the auth callout's answers, for `cistore serve` only.
	IssuerSeedFile = "cistore-issuer.seed"
)

// JobsAccount is the account job users are put in by the callout.
const JobsAccount = "CISTORE_JOBS"

// JobCallerAccount is the account that calls the job service.
const JobCallerAccount = "JOBCALLER"

// OwnerAccount is the account of the owner's computers.
const OwnerAccount = "OWNER"

// Credentials is one login.
type Credentials = brokerlogin.Credentials

// LoadCredentials reads a credentials file as broker-config writes it. A program that signs in reads it with
// brokerlogin.Load, which also takes a key.
func LoadCredentials(path string) (Credentials, error) {
	var c Credentials
	data, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil || c.User == "" || c.Password == "" {
		return c, fmt.Errorf("%s is not a credentials file", path)
	}
	return c, nil
}

const idleUser = "idle"

// Logins are the static logins, with fresh passwords or keys, and the seed of the callout's issuer key.
type Logins struct {
	Pool, Agent, Monitor, Serve, Driver, Jobs, Caller, NeedsYou, Owner Credentials
	IssuerSeed                                                         string
	Boxes                                                              []BoxLogins // one for each product box
	Computers                                                          computers.List
	Idle                                                               Credentials
	// publics is the public key of each login that is a key, by user name.
	publics map[string]string
	// issuer is the public half of the issuer key of a config being rewritten, whose seed is not to hand.
	issuer string
}

type named struct {
	login *Credentials
	user  string
}

// named are l's own static logins with their user names, in the order their passwords are drawn.
func (l *Logins) named() []named {
	return []named{{&l.Pool, "pool"}, {&l.Agent, "agent"}, {&l.Monitor, "monitor"}, {&l.Serve, "serve"}, {&l.Driver, "driver"},
		{&l.Jobs, "jobs"}, {&l.Caller, "jobcaller"}, {&l.NeedsYou, "needsyou"}, {&l.Owner, "owner"}}
}

func password(r io.Reader) (string, error) {
	raw := make([]byte, 24)
	_, err := io.ReadFull(r, raw)
	return hex.EncodeToString(raw), err
}

// NewLogins makes the logins, those of each product box in boxes and the issuer key; passwords and the key come from r
// (crypto/rand when nil).
func NewLogins(r io.Reader, boxes ...string) (Logins, error) {
	if r == nil {
		r = rand.Reader
	}
	var l Logins
	for _, s := range l.named() {
		var err error
		s.login.User = s.user
		if s.login.Password, err = password(r); err != nil {
			return l, err
		}
	}
	raw := make([]byte, 32)
	if _, err := io.ReadFull(r, raw); err != nil {
		return l, err
	}
	kp, err := nkeys.FromRawSeed(nkeys.PrefixByteAccount, raw)
	if err != nil {
		return l, err
	}
	seed, err := kp.Seed()
	if err != nil {
		return l, err
	}
	l.IssuerSeed = string(seed)
	for i, box := range boxes {
		if slices.Contains(boxes[:i], box) {
			return l, fmt.Errorf("product box %q is named twice", box)
		}
		b, err := newBoxLogins(box, r)
		if err != nil {
			return l, err
		}
		l.Boxes = append(l.Boxes, b)
	}
	return l, nil
}

// cistore's subjects. serve takes the token requests, each job's link and written subjects, and answers the callout;
// a driver asks for tokens, hears every written and asks for the last one of a key; a job's own user is granted by serve.
const (
	subjectCallout  = "$SYS.REQ.USER.AUTH"
	subjectToken    = "cistore.token.request"
	subjectWritten  = "cistore.written.>"
	subjectLookup   = "cistore.lookup"  // a driver asks serve for the last written event of a key
	subjectReports  = "cistore.reports" // the monitor asks serve for the last report of each job
	subjectReport   = "cistore.job.*.report"
	subjectProgress = "cistore.job.*.progress" // an entry of a plan's log, stored by serve
)

// agentServices and monitorServices are what CI exports to each account.
var (
	agentServices   = []string{pool.SubjectRequest, pool.SubjectRenew, pool.SubjectMine, pool.SubjectRelease}
	monitorServices = []string{pool.SubjectList}
)

// bucketPublish is all a service's login may publish: the writes to its bucket and the JetStream calls a key-value
// client makes on the bucket's own stream. Nothing that purges or deletes a stream, nothing of another bucket.
func bucketPublish(bucket string) []string {
	stream := "KV_" + bucket
	return []string{"$JS.API.INFO", "$KV." + bucket + ".>",
		"$JS.API.STREAM.CREATE." + stream, "$JS.API.STREAM.UPDATE." + stream, "$JS.API.STREAM.INFO." + stream,
		"$JS.API.STREAM.MSG.GET." + stream, "$JS.API.DIRECT.GET." + stream, "$JS.API.DIRECT.GET." + stream + ".>",
		"$JS.API.CONSUMER.CREATE." + stream, "$JS.API.CONSUMER.CREATE." + stream + ".>",
		"$JS.API.CONSUMER.DURABLE.CREATE." + stream + ".>", "$JS.API.CONSUMER.INFO." + stream + ".>",
		"$JS.API.CONSUMER.DELETE." + stream + ".>", "$JS.API.CONSUMER.MSG.NEXT." + stream + ".>", "$JS.ACK." + stream + ".>"}
}

func list(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// Text is the nats-server config for the broker b and the logins l.
func Text(b pool.Broker, l Logins) (string, error) {
	host, port, err := net.SplitHostPort(b.Listen)
	if err != nil || host == "" {
		return "", fmt.Errorf("broker.listen %q is not host:port", b.Listen)
	}
	if n, err := strconv.Atoi(port); err != nil || n < -1 || n == 0 || n > 65535 {
		return "", fmt.Errorf("broker.listen %q has no usable port", b.Listen)
	}
	if b.StoreDir == "" {
		return "", fmt.Errorf("broker.store_dir is needed")
	}
	var out strings.Builder
	fmt.Fprintf(&out, "# generated by pod-pool broker-config; do not edit\n%sserver_name: \"pod-pool\"\nhost: %q\nport: %s\n", l.keyLines(), host, port)
	fmt.Fprintf(&out, "jetstream {\n  store_dir: %q\n  max_memory_store: 16MB\n  max_file_store: 256MB\n}\n", b.StoreDir)
	var exports, agentImports, monitorImports, callerImports, ownerImports, podImports []string
	agents, boxes := []string{"AGENT"}, []string{} // the accounts that call the agents' services, and the product boxes' alone
	for _, b := range l.Boxes {
		agents, boxes = append(agents, b.account()), append(boxes, b.account())
	}
	for _, s := range agentServices {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: %s}", s, list(agents)))
		agentImports = append(agentImports, fmt.Sprintf("{service: {account: \"CI\", subject: %q}}", s))
	}
	for _, s := range monitorServices {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: [\"MONITOR\"]}", s))
		monitorImports = append(monitorImports, fmt.Sprintf("{service: {account: \"CI\", subject: %q}}", s))
	}
	for _, s := range jobs.Services {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: [%q]}", s, JobCallerAccount))
		callerImports = append(callerImports, fmt.Sprintf("{service: {account: \"CI\", subject: %q}}", s))
	}
	for _, s := range needsyou.OwnerServices {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: [%q]}", s, OwnerAccount))
		ownerImports = append(ownerImports, fmt.Sprintf("{service: {account: \"CI\", subject: %q}}", s))
	}
	for _, s := range needsyou.PodServices {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: [%q]}", s, JobsAccount))
		podImports = append(podImports, fmt.Sprintf("{service: {account: \"CI\", subject: %q}}", s))
	}
	ciUser := func(c Credentials, bucket string, services []string) string {
		return l.entry(c, fmt.Sprintf(", permissions: {publish: {allow: %s}, subscribe: {allow: %s}, allow_responses: true}",
			list(bucketPublish(bucket)), list(append([]string{"_INBOX.>"}, services...))))
	}
	fmt.Fprintf(&out, "accounts {\n  CI {\n    jetstream: enabled\n    users = [%s, %s, %s]\n    exports = [%s]\n  }\n",
		ciUser(l.Pool, pool.Bucket, pool.Services), ciUser(l.Jobs, jobs.Bucket, jobs.Services),
		ciUser(l.NeedsYou, needsyou.Bucket, needsyou.Services), strings.Join(exports, ", "))
	fmt.Fprintf(&out, "  %s {\n    users = [%s]\n    imports = [%s]\n  }\n", OwnerAccount, l.users(l.Owner, "owner", ""), strings.Join(ownerImports, ", "))
	agentImports = append(agentImports, fmt.Sprintf("{service: {account: \"MONITOR\", subject: %q}}", modellogin.Subject))
	for _, b := range l.Boxes {
		callerImports = append(callerImports, b.callerImports()...)
	}
	// an agent asks for the model login and never answers it: only the monitor serves it
	denied := fmt.Sprintf("{subscribe: {deny: [%q]}}", modellogin.Subject)
	fmt.Fprintf(&out, "  AGENT {\n    users = [%s]\n    imports = [%s]\n  }\n", l.users(l.Agent, "agent", denied), strings.Join(agentImports, ", "))
	monitorImports = append(monitorImports, fmt.Sprintf("{service: {account: %q, subject: %q}}", JobsAccount, subjectReports))
	monitorExports := fmt.Sprintf("{service: %q, accounts: %s}", modellogin.Subject, list(agents))
	monitors := l.users(l.Monitor, "monitor", "")
	if l.Idle.User != "" {
		monitors += ", " + l.entry(l.Idle, fmt.Sprintf(", permissions: {publish: {allow: %s}, subscribe: {allow: [\"_INBOX.>\"]}}", list(monitorServices)))
	}
	fmt.Fprintf(&out, "  MONITOR {\n    users = [%s]\n    exports = [%s]\n    imports = [%s]\n  }\n", monitors, monitorExports, strings.Join(monitorImports, ", "))
	fmt.Fprintf(&out, "  %s {\n    users = [%s]\n    imports = [%s]\n  }\n", JobCallerAccount, l.entry(l.Caller, ""), strings.Join(callerImports, ", "))
	serve := l.entry(l.Serve, fmt.Sprintf(", permissions: {publish: {allow: %s}, subscribe: {allow: %s}, allow_responses: true}", list([]string{subjectWritten}),
		list([]string{subjectCallout, subjectToken, subjectLookup, subjectReports, subjectReport, subjectProgress, "cistore.job.*.link", "cistore.job.*.written",
			boxreading.SubjectCentral, boxreading.SubjectProducts})))
	driver := l.users(l.Driver, "driver", fmt.Sprintf("{publish: {allow: %s}, subscribe: {allow: %s}}",
		list([]string{subjectToken, subjectLookup, boxreading.SubjectCentral}), list([]string{subjectWritten, "_INBOX.>"})))
	jobExports := []string{fmt.Sprintf("{service: %q, accounts: [\"MONITOR\"]}", subjectReports)}
	if len(boxes) > 0 { // a product box's driver login is in its box's account
		jobExports = append(jobExports, fmt.Sprintf("{service: %q, accounts: %s}", subjectToken, list(boxes)),
			fmt.Sprintf("{service: %q, accounts: %s}", subjectLookup, list(boxes)), fmt.Sprintf("{stream: %q, accounts: %s}", subjectWritten, list(boxes)))
	}
	for _, b := range l.Boxes { // one subject a box, to its account alone: the subject then proves who sent the reading
		jobExports = append(jobExports, fmt.Sprintf("{service: %q, accounts: [%q]}", boxreading.SubjectProduct(b.Box), b.account()))
	}
	fmt.Fprintf(&out, "  %s {\n    users = [%s, %s]\n    exports = [%s]\n    imports = [%s]\n  }\n", JobsAccount, serve, driver, strings.Join(jobExports, ", "), strings.Join(podImports, ", "))
	for _, b := range l.Boxes {
		out.WriteString(b.accountText(l, agentImports))
	}
	out.WriteString("}\n")
	public := l.issuer
	if public == "" {
		issuer, err := nkeys.FromSeed([]byte(l.IssuerSeed))
		if err != nil {
			return "", fmt.Errorf("the issuer seed: %w", err)
		}
		public, _ = issuer.PublicKey()
	}
	var static []string
	for _, c := range l.static() {
		static = append(static, l.signsAs(c.User))
	}
	for _, c := range l.Computers {
		for _, account := range computers.Accounts {
			static = append(static, *c.Key(account))
		}
	}
	fmt.Fprintf(&out, "authorization {\n  auth_callout {\n    issuer: %q\n    account: %q\n    auth_users: %s\n  }\n}\n", public, JobsAccount, list(static))
	return out.String(), nil
}

// Made is what WriteFor makes the logins for.
type Made struct {
	Computers computers.List // each listed computer's keys are in the config
	Keys      bool           // a key in place of each password
	Boxes     []string       // the product boxes
}

// Write makes new logins and an issuer key and writes the config, each login's credentials file and the seed (readable by their owner only) into dir,
// with each product box's logins in BoxDir/<box>.
func Write(dir string, b pool.Broker, r io.Reader, boxes ...string) error {
	return WriteFor(dir, b, r, Made{Boxes: boxes})
}

// WriteFor is Write for what m says.
func WriteFor(dir string, b pool.Broker, r io.Reader, m Made) error {
	logins, err := NewLogins(r, m.Boxes...)
	if err != nil {
		return err
	}
	if m.Keys {
		if err := logins.UseKeys(r); err != nil {
			return err
		}
	}
	logins.Computers = m.Computers
	text, err := Text(b, logins)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(text), 0o600); err != nil {
		return err
	}
	files := map[string][]byte{IssuerSeedFile: []byte(logins.IssuerSeed + "\n")}
	if m.Keys {
		files[IdleCred], _ = json.Marshal(logins.Idle)
	}
	for file, c := range map[string]Credentials{PoolCred: logins.Pool, AgentCred: logins.Agent, MonitorCred: logins.Monitor,
		ServeCred: logins.Serve, DriverCred: logins.Driver, JobsCred: logins.Jobs, CallerCred: logins.Caller, NeedsYouCred: logins.NeedsYou, OwnerCred: logins.Owner} {
		files[file], _ = json.Marshal(c)
	}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
			return err
		}
	}
	return writeBoxes(dir, logins.Boxes)
}
