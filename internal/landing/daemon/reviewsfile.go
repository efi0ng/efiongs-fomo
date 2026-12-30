package daemon

import (
	"fmt"
	"regexp"
	"strings"
)

// Reviews is the daemon's review desk: the reviews sessions ask for on their pull requests, answered for the repositories
// listed here. It is the daemon's own, not a project's: the list does not depend on which projects land here. Each
// repository's bots and marker are read from its own review settings on its default branch, so nothing is written twice.
// Every key but template_from, model_key_secret and the deploy key's two is required.
type Reviews struct {
	Kind     string   `toml:"kind"`     // the job service's kind of a review: it takes no argument and finds its request itself
	Dir      string   `toml:"dir"`      // the review job's folder
	Progress []string `toml:"progress"` // the command that makes a plan's progress log link: the review job runs it with the plan's slug as its last argument and reads the link from its first output line (nothing: the plan has no entries)
	// Marks are optional: a repository's review settings may name a bot as `@NAME@`, filled from here (NAME = "login") before
	// the desk and the review job read them.
	Marks map[string]string `toml:"marks"`
	Repos []ReviewRepo      `toml:"repo"`
}

// ReviewRepo is one repository whose reviews the desk answers.
type ReviewRepo struct {
	Name         string `toml:"name"`          // owner/name
	Config       string `toml:"config"`        // its review settings: a path in it, read from its default branch
	Template     string `toml:"template"`      // the file with its two prompt templates, read from its default branch
	TemplateFrom string `toml:"template_from"` // optional: the repository that holds the template, when not this one
	ClientID     string `toml:"client_id"`     // the App's client id
	KeyFile      string `toml:"key_file"`      // the path of the App's private key
	// Optional, both or neither: the repository's own read-only deploy key, which the review's pod clones it with, and git's
	// ssh command with that key, for the review job's checkout.
	DeployKeyFile string `toml:"deploy_key_file,omitempty"`
	SSHCommand    string `toml:"ssh_command,omitempty"`
	// Optional: the name of the secret that holds this repository's model key, never its value; without it the desk's review
	// has no paid key. The repository's own settings choose no key.
	ModelKeySecret string `toml:"model_key_secret,omitempty"`
}

var markRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

var repoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// checkReviews refuses a [reviews] table with a key missing or empty, a repository named wrongly or twice, or a kind that
// cannot be a job kind.
func checkReviews(r *Reviews) error {
	if r == nil {
		return nil
	}
	switch {
	case !nameRe.MatchString(r.Kind) || len(r.Kind) > maxKind:
		return fmt.Errorf("[reviews] kind %q is lower-case letters, digits and - (at most %d), starting with a letter", r.Kind, maxKind)
	case strings.TrimSpace(r.Dir) == "":
		return fmt.Errorf("[reviews] dir is missing or empty")
	case len(r.Progress) == 0 || strings.TrimSpace(r.Progress[0]) == "":
		return fmt.Errorf("[reviews] progress is missing or empty")
	case len(r.Repos) == 0:
		return fmt.Errorf("[reviews] lists no [[reviews.repo]]")
	}
	for name := range r.Marks {
		if !markRe.MatchString(name) {
			return fmt.Errorf("[reviews.marks] %q is capital letters, digits and _, starting with a letter", name)
		}
	}
	seen := map[string]bool{}
	for i, repo := range r.Repos {
		where := fmt.Sprintf("[[reviews.repo]] %d (%s)", i+1, repo.Name)
		for _, k := range [][2]string{{"config", repo.Config}, {"template", repo.Template}, {"client_id", repo.ClientID}, {"key_file", repo.KeyFile}} {
			if strings.TrimSpace(k[1]) == "" {
				return fmt.Errorf("%s: %s is missing or empty", where, k[0])
			}
		}
		switch {
		case !repoRe.MatchString(repo.Name):
			return fmt.Errorf("%s: name is owner/name", where)
		case repo.TemplateFrom != "" && !repoRe.MatchString(repo.TemplateFrom):
			return fmt.Errorf("%s: template_from is owner/name", where)
		case seen[strings.ToLower(repo.Name)]:
			return fmt.Errorf("%s: the repository is listed twice", where)
		case (repo.DeployKeyFile == "") != (repo.SSHCommand == ""):
			return fmt.Errorf("%s: deploy_key_file and ssh_command come together", where)
		}
		seen[strings.ToLower(repo.Name)] = true
	}
	return nil
}
