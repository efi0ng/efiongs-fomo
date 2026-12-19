package githubapp

// Permissions are the installation token's grants, asked per use: a token never carries more than its use needs.
type Permissions map[string]string

var (
	// ReadWrite comments on PRs and reads them; nothing more is asked of GitHub.
	ReadWrite = Permissions{"pull_requests": "write", "issues": "write", "contents": "read", "metadata": "read"}
	// ContentsWrite is what GitHub demands to mark a PR ready, enable auto-merge or push.
	ContentsWrite = Permissions{"pull_requests": "write", "issues": "write", "contents": "write", "metadata": "read"}
	// PushOwn also lets a push change .github/workflows: the checkout's own repository only.
	PushOwn = Permissions{"pull_requests": "write", "issues": "write", "contents": "write", "metadata": "read", "workflows": "write"}
	// PushNamed is all a credential asked for one named repository gets.
	PushNamed = Permissions{"contents": "write"}
)

// ForSubmit is the token a submit needs: a draft that stays a draft only reads; a final submit may take a draft out
// of draft and turn on auto-merge, which need contents write.
func ForSubmit(draft bool) Permissions {
	if draft {
		return ReadWrite
	}
	return ContentsWrite
}

var (
	// StatusWrite is the daemon's token: it comments on PRs, reads them and writes commit statuses.
	StatusWrite = Permissions{"pull_requests": "write", "issues": "write", "contents": "read", "metadata": "read", "statuses": "write"}
	// WatchRead is all a pull request watch needs: the pull request and the statuses of its head, read only.
	WatchRead = Permissions{"pull_requests": "read", "statuses": "read", "metadata": "read"}
)
