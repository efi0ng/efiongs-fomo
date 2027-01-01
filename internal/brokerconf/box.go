package brokerconf

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/boxreading"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

// A product box runs a product's code as root, so its logins are in an account of its own: what it may reach is what that
// account imports, and nothing another account's subscriber or reply travels on.
//
//	BOX_<box>   jobs-<box>       the box's job service: its own bucket, its four jobs.<box>. services, and publishing the
//	                             stage words and end of its jobs, which the account exports to JOBCALLER only
//	            jobcaller-<box>  jobs.<box>.list, for the box's self-update to ask whether a job runs
//	            agent-<box>      an agent login's services: pods.request, renew, mine and release, and models.login
//	            driver-<box>     asks serve for a job's token and for a key's last written event, hears every written, and
//	                             sends serve the box's own health reading

// BoxDir is the folder of the output folder that holds each product box's logins, one folder for each box.
const BoxDir = "products"

// BoxFiles are the login files of a product box, each named as the box names it.
var BoxFiles = []string{JobsCred, CallerCred, AgentCred, DriverCred}

// BoxLogins are one product box's logins.
type BoxLogins struct {
	Box                         string
	Jobs, Caller, Agent, Driver Credentials
}

// each are the box's logins in the order of BoxFiles.
func (b *BoxLogins) each() []*Credentials {
	return []*Credentials{&b.Jobs, &b.Caller, &b.Agent, &b.Driver}
}

// boxUsers begin the user names of a box's logins, in the order of BoxFiles.
var boxUsers = []string{"jobs", "jobcaller", "agent", "driver"}

// newBoxLogins makes a product box's logins, their passwords from r.
func newBoxLogins(box string, r io.Reader) (BoxLogins, error) {
	b := BoxLogins{Box: box}
	if !jobs.ValidBox(box) {
		return b, fmt.Errorf("product box %q is not a host name (lower-case letters, digits and -)", box)
	}
	for i, user := range boxUsers {
		c := b.each()[i]
		c.User = user + "-" + box
		var err error
		if c.Password, err = password(r); err != nil {
			return b, err
		}
	}
	return b, nil
}

func (b BoxLogins) account() string { return "BOX_" + b.Box }

// users are the box's logins, which the auth callout is never asked about.
func (b BoxLogins) users() []string {
	return []string{b.Jobs.User, b.Caller.User, b.Agent.User, b.Driver.User}
}

func (b BoxLogins) user(c Credentials, publish, subscribe []string, more string) string {
	return fmt.Sprintf("{user: %q, password: %q, permissions: {publish: {allow: %s}, subscribe: {allow: %s}%s}}",
		c.User, c.Password, list(publish), list(append([]string{"_INBOX.>"}, subscribe...)), more)
}

// accountText is the box's account. agentImports are what every agent login imports.
func (b BoxLogins) accountText(agentImports []string) string {
	services := jobs.ServicesOn(b.Box)
	var exports []string
	for _, s := range services {
		exports = append(exports, fmt.Sprintf("{service: %q, accounts: [%q]}", s, JobCallerAccount))
	}
	for _, s := range jobs.EventSubjects(b.Box) {
		exports = append(exports, fmt.Sprintf("{stream: %q, accounts: [%q]}", s, JobCallerAccount))
	}
	imports := append([]string{}, agentImports...)
	reading := boxreading.SubjectProduct(b.Box)
	for _, s := range []string{jobtoken.Subject, subjectLookup, reading} {
		imports = append(imports, fmt.Sprintf("{service: {account: %q, subject: %q}}", JobsAccount, s))
	}
	imports = append(imports, fmt.Sprintf("{stream: {account: %q, subject: %q}}", JobsAccount, subjectWritten))
	users := []string{
		b.user(b.Jobs, append(bucketPublish(jobs.BucketOf(b.Box)), jobs.EventSubjects(b.Box)...), services, ", allow_responses: true"),
		b.user(b.Caller, []string{jobs.SubjectOn(b.Box, jobs.SubjectList)}, nil, ""),
		b.user(b.Agent, append(append([]string{}, agentServices...), modellogin.Subject), nil, ""),
		b.user(b.Driver, []string{jobtoken.Subject, subjectLookup, reading}, []string{subjectWritten}, ""),
	}
	return fmt.Sprintf("  %q {\n    jetstream: enabled\n    users = [%s]\n    exports = [%s]\n    imports = [%s]\n  }\n",
		b.account(), strings.Join(users, ", "), strings.Join(exports, ", "), strings.Join(imports, ", "))
}

// callerImports are what JOBCALLER takes of the box: its job service's calls, and its jobs' stages and ends.
func (b BoxLogins) callerImports() []string {
	var out []string
	for _, s := range jobs.ServicesOn(b.Box) {
		out = append(out, fmt.Sprintf("{service: {account: %q, subject: %q}}", b.account(), s))
	}
	for _, s := range jobs.EventSubjects(b.Box) {
		out = append(out, fmt.Sprintf("{stream: {account: %q, subject: %q}}", b.account(), s))
	}
	return out
}

// writeBoxes writes each box's login files under dir.
func writeBoxes(dir string, boxes []BoxLogins) error {
	for _, b := range boxes {
		folder := filepath.Join(dir, BoxDir, b.Box)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		for i, c := range b.each() {
			data, _ := json.Marshal(c)
			if err := os.WriteFile(filepath.Join(folder, BoxFiles[i]), data, 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}
