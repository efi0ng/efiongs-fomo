package reviewdesk

import (
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
)

// Repos are the repositories of a daemon file's [reviews] table, each with its own client of the App named for it: the
// desk and the review job answer the same ones.
func Repos(r *daemon.Reviews) []Repo {
	var repos []Repo
	for _, each := range r.Repos {
		client := &githubapp.Client{ClientID: each.ClientID, KeyFile: each.KeyFile, Repo: each.Name, Permissions: githubapp.ReadWrite, Limit: daemon.CallLimit}
		repos = append(repos, Repo{Name: each.Name, Config: each.Config, Template: each.Template, TemplateFrom: each.TemplateFrom, GitHub: client,
			DeployKeyFile: each.DeployKeyFile, SSHCommand: each.SSHCommand, ModelKeySecret: each.ModelKeySecret})
	}
	return repos
}
