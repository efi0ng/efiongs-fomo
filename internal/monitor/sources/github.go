package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
)

// GitHub is read as the App the computer's secrets name (the landing's: it may read the comments the sessions' App cannot). The Factory's
// own client signs in and mints an installation token for the one repository, minted again a minute before it ends; the token asks for read
// permissions only, so nothing the Monitor does writes anything. One GitHub is one project's repository: a project that cannot be read says
// "can't tell" for itself and leaves the others shown.
const (
	// MergedWindow is the most recently updated pull requests read: GitHub's largest page (about 5 days of them).
	MergedWindow = 100
	githubPage   = 100
	// maxPages ends a list that never ends (an endpoint that ignores page answers a full page every time): 5,000 items, far past any real list.
	maxPages = 50
)

// readPermissions are what the Monitor's token asks for: look at pull requests, their comments and events, statuses and a repository's tags.
var readPermissions = githubapp.Permissions{"pull_requests": "read", "issues": "read", "metadata": "read", "statuses": "read", "contents": "read"}

// Repo is one listed project's repository with what its own settings say of it.
type Repo struct {
	Project    string // the name the settings give it
	Repository string // owner/name
	Landing    bool   // whether it lands through the Factory's landing
	Owner      string // the login whose approval counts; the secrets' GITHUB_OWNER_LOGIN when its settings name none
	Target     string // the branch it lands on
	DraftMark  string // in the body of a draft submit's pull request
	Bots       results.Bots
	Releases   []release.Line
	// AcceptLabel is the label by which the owner accepts a flaky test.
	AcceptLabel string
}

// GitHubDeps are what the readings of GitHub are made of: the secrets, the network and the clock. Tests give recorded answers.
type GitHubDeps struct {
	Secrets Secrets
	HTTP    *http.Client // nil: the usual client with its time limit
	BaseURL string       // GitHub's REST root unless a test sets it
	Now     func() time.Time
}

type cachedBody struct {
	etag string
	body []byte
}

// GitHub is one client for every reading of one repository: the token and the answers kept for conditional requests are shared (the readings
// run on their own goroutines).
type GitHub struct {
	Repo Repo
	deps GitHubDeps

	mu     sync.Mutex
	client *githubapp.Client
	cache  map[string]cachedBody
}

// NewGitHub is a client that reads the secrets on the first question, so missing ones read as "can't tell" and never stop the window from
// opening.
func NewGitHub(r Repo, d GitHubDeps) *GitHub {
	return &GitHub{Repo: r, deps: d, cache: map[string]cachedBody{}}
}

// api is the Factory's client for the repository, made once the secrets can be read.
func (g *GitHub) api() (*githubapp.Client, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client != nil {
		return g.client, nil
	}
	values, err := g.deps.Secrets()
	if err != nil {
		return nil, unavailableBecause(err.Error(), "the secrets files can't be read")
	}
	var missing []string
	for _, k := range []string{keyGitHubClient, keyGitHubKeyFile} {
		if values[k] == "" {
			missing = append(missing, k)
		}
	}
	if g.Repo.Owner == "" && values[keyGitHubOwner] == "" {
		missing = append(missing, keyGitHubOwner)
	}
	if len(missing) > 0 {
		return nil, unavailable("not set in the secrets files: %s", strings.Join(missing, ", "))
	}
	if g.Repo.Owner == "" {
		g.Repo.Owner = values[keyGitHubOwner]
	}
	g.client = &githubapp.Client{ClientID: values[keyGitHubClient], KeyFile: values[keyGitHubKeyFile], Repo: g.Repo.Repository, Permissions: readPermissions,
		BaseURL: g.deps.BaseURL, HTTP: g.deps.HTTP, Now: g.deps.Now}
	return g.client, nil
}

// failure is a call's failure in plain words; the whole failure (no token is in it) goes on for the log.
func failure(err error) error {
	var unreadable *Unavailable
	if errors.As(err, &unreadable) {
		return err
	}
	var api *githubapp.APIError
	switch {
	case errors.As(err, &api) && api.Malformed:
		return unavailableBecause(err.Error(), "GitHub's answer wasn't understood")
	case errors.As(err, &api) && api.Status != 0:
		// The log keeps the call and its status; GitHub's reply text stays out, so nothing a reply might echo reaches a log.
		words := strings.Fields(err.Error())
		return unavailableBecause(strings.Join(words[:min(3, len(words))], " "), "GitHub refused the question (%d)", api.Status)
	case errors.As(err, &api):
		return unavailableBecause(err.Error(), "GitHub could not be reached")
	}
	return unavailableBecause(err.Error(), "the GitHub App couldn't sign in")
}

// get is a GET of one of the repository's paths that sends the kept ETag and, on 304 (which does not count against the rate limit), returns the
// kept body. The token never leaves the header.
func (g *GitHub) get(c *githubapp.Client, path string) ([]byte, error) {
	ctx := context.Background()
	token, err := c.Token(ctx)
	if err != nil {
		return nil, failure(err)
	}
	base := g.deps.BaseURL
	if base == "" {
		base = githubapp.API
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, unavailable("GitHub could not be reached")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "fomo-monitor")
	g.mu.Lock()
	kept, have := g.cache[path]
	g.mu.Unlock()
	if have {
		req.Header.Set("If-None-Match", kept.etag)
	}
	httpc := g.deps.HTTP
	if httpc == nil {
		httpc = &http.Client{Timeout: time.Minute}
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, unavailable("GitHub could not be reached")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case err != nil:
		return nil, unavailable("GitHub could not be reached")
	case resp.StatusCode == http.StatusNotModified && have:
		return kept.body, nil
	case resp.StatusCode != http.StatusOK:
		return nil, unavailable("GitHub refused GET %s (%d)", strings.SplitN(path, "?", 2)[0], resp.StatusCode)
	}
	g.mu.Lock()
	if etag := resp.Header.Get("ETag"); etag != "" {
		g.cache[path] = cachedBody{etag, body}
	} else {
		delete(g.cache, path)
	}
	g.mu.Unlock()
	return body, nil
}

// getAll is every item of a paged list, for the endpoints that honour per_page and page; more than maxPages pages is "can't tell".
func getAll[T any](g *GitHub, c *githubapp.Client, path string) ([]T, error) {
	joiner := "?"
	if strings.Contains(path, "?") {
		joiner = "&"
	}
	var all []T
	for page := 1; page <= maxPages; page++ {
		body, err := g.get(c, fmt.Sprintf("%s%sper_page=%d&page=%d", path, joiner, githubPage, page))
		if err != nil {
			return nil, err
		}
		var got []T
		if json.Unmarshal(body, &got) != nil {
			return nil, unavailable("GitHub's answer wasn't understood")
		}
		all = append(all, got...)
		if len(got) < githubPage {
			return all, nil
		}
	}
	return nil, unavailable("GitHub's list of %s never ended", strings.SplitN(path, "?", 2)[0])
}

// OpenPull is an open pull request as GitHub gives it, with its reviews and its label and review-dismissal events, and what the queue's rules
// need that only GitHub can say: the landing bot's statuses of its head, and when the owner's go-ahead counts from.
type OpenPull struct {
	githubapp.Pull // Mergeable is GitHub's word on whether it merges into its base: nil until GitHub has worked it out
	// Statuses are the landing's own statuses of the head's landing context, newest first (queue.OwnedStatuses); none for a project with no landing.
	Statuses []githubapp.Status
	// Approval is when the owner's approval of this head, or of an older one GitHub kept, counts from (queue.ApprovalAt); zero for none.
	Approval time.Time
	// LabelAt is when the owner last put the accept-flaky label on, zero for never.
	LabelAt time.Time
}

// PullRequests are one repository's open pull requests, with the facts the queue's rules read them against.
type PullRequests struct {
	Project, Repository string
	Owner               string // whose approval counts
	Target              string // the branch it lands on
	DraftMarker         string // in the body of a draft submit's pull request
	Landing             bool   // whether the project lands through the Factory's landing
	Pulls               []OpenPull
}

// ReadPullRequests reads the open pull requests with their reviews, events, head statuses and mergeability (conditional requests: an unchanged
// page costs no rate limit). A pull request GitHub says does not merge has Mergeable false; one GitHub has not worked out has none.
func ReadPullRequests(g *GitHub) (PullRequests, error) {
	c, err := g.api()
	if err != nil {
		return PullRequests{}, err
	}
	ctx := context.Background()
	pulls, err := c.OpenPRs(ctx)
	if err != nil {
		return PullRequests{}, failure(err)
	}
	r := g.Repo
	out := PullRequests{Project: r.Project, Repository: r.Repository, Owner: r.Owner, Target: r.Target, DraftMarker: r.DraftMark, Landing: r.Landing}
	for _, pr := range pulls {
		open := OpenPull{Pull: pr}
		body, err := g.get(c, fmt.Sprintf("/repos/%s/pulls/%d", r.Repository, pr.Number))
		if err != nil {
			return PullRequests{}, err
		}
		var page struct {
			Mergeable *bool `json:"mergeable"`
		}
		if json.Unmarshal(body, &page) != nil {
			return PullRequests{}, unavailable("GitHub's answer wasn't understood")
		}
		open.Mergeable = page.Mergeable
		if r.Landing {
			rows, err := c.Statuses(ctx, pr.Head.SHA)
			if err != nil {
				return PullRequests{}, failure(err)
			}
			open.Statuses = queue.OwnedStatuses(rows, r.Bots.Landing)
			if open.Approval, err = queue.ApprovalAt(ctx, pr, g.Repo.Owner, c.ApprovalPreserved); err != nil {
				return PullRequests{}, failure(err)
			}
			open.LabelAt = queue.OwnerLabelTime(pr, r.AcceptLabel, r.Owner)
		}
		out.Pulls = append(out.Pulls, open)
	}
	return out, nil
}

// PullRequestsSource asks every 60 s.
func PullRequestsSource(g *GitHub) Source {
	return Named{N: SourceName("pulls", g.Repo.Project), L: "Pull requests", Do: func() (any, error) { return ReadPullRequests(g) }}
}

// SourceName is the name of a reading made for one project: the kind and the project, as the window finds them.
func SourceName(kind, project string) string { return kind + ":" + project }

// KindOf is the kind and the project of a name SourceName made; the project is empty for a reading that is of no one project.
func KindOf(name string) (kind, project string) {
	kind, project, _ = strings.Cut(name, ":")
	return kind, project
}
