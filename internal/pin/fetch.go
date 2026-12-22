package pin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// GitHubAPI is the address of GitHub's API.
const GitHubAPI = "https://api.github.com"

const (
	// maxTries is how often one request is tried before the check stops.
	maxTries = 3
	// retryGap is the least wait before a repeat; the n-th repeat waits n times it (5, then 10 seconds).
	retryGap = 5 * time.Second
	// rateLimitWait is a rate limit's wait when GitHub names neither Retry-After nor a reset time.
	rateLimitWait = 60 * time.Second
	// maxWait is the longest wait the check takes; a rate limit that asks for more stops it at once.
	maxWait = 2 * time.Minute
)

// Checker reads a pull request and its release from GitHub and judges it. API is the server's address (a test gives
// its own, on 127.0.0.1). Token, when set, goes with every request, the release asset's included: Go's client drops it
// when GitHub redirects the asset to another domain. Log, when set, gets one line for each failed try and one at the
// end; Sleep and Now are the clock (nil: the real one).
type Checker struct {
	API, Token string
	Client     *http.Client
	Log        io.Writer
	Sleep      func(time.Duration)
	Now        func() time.Time
	tally      *tally
}

// tally is one check's count of requests and the last allowance GitHub reported.
type tally struct {
	requests                       int
	limit, remaining, reset, which string
}

// NewChecker reads from GitHub's API.
func NewChecker(token string) Checker {
	return Checker{API: GitHubAPI, Token: token, Client: &http.Client{Timeout: 60 * time.Second}}
}

func (c Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c Checker) sleep(d time.Duration) {
	if c.Sleep != nil {
		c.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (c Checker) logf(format string, args ...any) {
	if c.Log != nil {
		fmt.Fprintf(c.Log, "pincheck: "+format+"\n", args...)
	}
}

// request is one read: what it is (for the reason and the log), its address, and whether "not found" may yet change
// (a release or its manifest.json just published).
type request struct {
	what, url, accept string
	retryNotFound     bool
}

// attempt is the outcome of one try that failed.
type attempt struct {
	status    int    // 0: no response
	message   string // GitHub's message, or the network error
	retry     bool
	rateLimit bool
	wait      time.Duration // set for a rate limit
	header    http.Header
}

// describe is the failure as the reason says it.
func (a attempt) describe() string {
	if a.status == 0 {
		return a.message
	}
	if a.message == "" {
		return fmt.Sprintf("HTTP %d", a.status)
	}
	return fmt.Sprintf("HTTP %d (%s)", a.status, a.message)
}

// get reads r, trying again after a network error or timeout, HTTP 5xx, a rate limit, or a "not found" that may yet
// change; any other refusal stops at once. A repeat never comes sooner than retryGap.
func (c Checker) get(r request) ([]byte, error) {
	for try := 1; ; try++ {
		data, a := c.once(r)
		if a == nil {
			return data, nil
		}
		wait := time.Duration(try) * retryGap
		if a.rateLimit {
			wait = max(a.wait, retryGap)
		}
		last := !a.retry || try == maxTries || wait > maxWait
		chosen := "none, stopping"
		if !last {
			chosen = wait.String()
		}
		c.logf("%s failed, try %d of %d: %s; x-ratelimit-limit=%s remaining=%s reset=%s resource=%s retry-after=%s request-id=%s; wait %s",
			r.what, try, maxTries, a.describe(), hv(a.header, "X-Ratelimit-Limit"), hv(a.header, "X-Ratelimit-Remaining"),
			hv(a.header, "X-Ratelimit-Reset"), hv(a.header, "X-Ratelimit-Resource"), hv(a.header, "Retry-After"),
			hv(a.header, "X-Github-Request-Id"), chosen)
		if last {
			msg := fmt.Sprintf("%s: %s", r.what, a.describe())
			switch {
			case a.rateLimit && wait > maxWait:
				msg += fmt.Sprintf("; rate limited until %s", c.now().Add(wait).UTC().Format(time.RFC3339))
			case try > 1:
				msg += fmt.Sprintf(" (after %d tries)", try)
			}
			return nil, errors.New(msg)
		}
		c.sleep(wait)
	}
}

func hv(h http.Header, key string) string {
	if v := h.Get(key); v != "" {
		return v
	}
	return "-"
}

// once tries r one time: the body, or why it failed.
func (c Checker) once(r request) ([]byte, *attempt) {
	req, err := http.NewRequest(http.MethodGet, r.url, nil)
	if err != nil {
		return nil, &attempt{message: err.Error()}
	}
	req.Header.Set("Accept", r.accept)
	req.Header.Set("User-Agent", "fomo-pin-check")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if c.tally != nil {
		c.tally.requests++
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, &attempt{message: networkError(err), retry: true, header: http.Header{}}
	}
	defer resp.Body.Close()
	c.note(resp.Header)
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, &attempt{status: resp.StatusCode, message: networkError(err), retry: true, header: resp.Header}
	}
	if resp.StatusCode == http.StatusOK {
		return body, nil
	}
	a := &attempt{status: resp.StatusCode, message: githubMessage(body), header: resp.Header}
	switch {
	case c.rateLimited(resp.StatusCode, resp.Header, a.message):
		a.rateLimit, a.retry, a.wait = true, true, c.rateLimitWait(resp.Header)
	case resp.StatusCode >= 500:
		a.retry = true
	case resp.StatusCode == http.StatusNotFound:
		a.retry = r.retryNotFound
	}
	return nil, a
}

// note keeps the allowance GitHub last reported, for the closing line.
func (c Checker) note(h http.Header) {
	if c.tally == nil || h.Get("X-Ratelimit-Remaining") == "" {
		return
	}
	c.tally.limit, c.tally.remaining = h.Get("X-Ratelimit-Limit"), h.Get("X-Ratelimit-Remaining")
	c.tally.reset, c.tally.which = h.Get("X-Ratelimit-Reset"), h.Get("X-Ratelimit-Resource")
}

// rateLimited: a 429, or a 403 that names a limit (Retry-After, no allowance left, or a secondary limit).
func (c Checker) rateLimited(status int, h http.Header, message string) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	return status == http.StatusForbidden && (h.Get("Retry-After") != "" || h.Get("X-Ratelimit-Remaining") == "0" ||
		strings.Contains(strings.ToLower(message), "secondary rate limit"))
}

// rateLimitWait is what GitHub asks for: Retry-After, else until x-ratelimit-reset, else rateLimitWait.
func (c Checker) rateLimitWait(h http.Header) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if s, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return time.Duration(s) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil {
			return max(t.Sub(c.now()), 0)
		}
	}
	if v := h.Get("X-Ratelimit-Reset"); v != "" {
		if s, err := strconv.ParseInt(v, 10, 64); err == nil {
			return max(time.Unix(s, 0).Sub(c.now()), 0)
		}
	}
	return rateLimitWait
}

// githubMessage is the "message" of GitHub's error body, else the start of the body.
func githubMessage(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) == nil && e.Message != "" {
		return e.Message
	}
	s := strings.Join(strings.Fields(string(body)), " ")
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// networkError says what went wrong without the address: a redirected asset's query is signed, and Go's errors carry
// it.
func networkError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "timed out"
		}
		err = ue.Err
	}
	return "network error: " + err.Error()
}

func (c Checker) json(what, rawURL string, into any) error {
	data, err := c.get(request{what: what, url: rawURL, accept: "application/vnd.github+json"})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

// pages reads every page of a list, 100 to a page, until one is short.
func pages[T any](c Checker, what, rawURL string) ([]T, error) {
	var items []T
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	for page := 1; ; page++ {
		var batch []T
		if err := c.json(fmt.Sprintf("%s, page %d", what, page), fmt.Sprintf("%s%sper_page=100&page=%d", rawURL, sep, page), &batch); err != nil {
			return nil, err
		}
		items = append(items, batch...)
		if len(batch) < 100 {
			return items, nil
		}
	}
}

func (c Checker) raw(repo, path, ref string) ([]byte, error) {
	escaped := (&url.URL{Path: path}).EscapedPath()
	return c.get(request{what: fmt.Sprintf("the file %s at %s", path, ref),
		url:    fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", c.API, repo, escaped, url.QueryEscape(ref)),
		accept: "application/vnd.github.raw+json"})
}

type login struct {
	Login string `json:"login"`
}

// Check judges pull request number of repo at head commit sha: "" when it is a pure pin, else the reason. Any error is
// a reason (it fails closed), naming the request that failed and why.
func (c Checker) Check(repo string, number int, sha string) string {
	c.tally = &tally{}
	why, err := c.check(repo, number, sha)
	allowance := "not reported"
	if t := c.tally; t.remaining != "" {
		allowance = fmt.Sprintf("%s of %s left (%s, resets %s)", t.remaining, t.limit, t.which, t.reset)
	}
	c.logf("%d requests to GitHub; allowance %s", c.tally.requests, allowance)
	if err != nil {
		return fmt.Sprintf("could not read %v", err)
	}
	return why
}

func (c Checker) check(repo string, number int, sha string) (string, error) {
	var pull struct {
		Head struct{ SHA string }
		Base struct{ SHA string }
	}
	prURL := fmt.Sprintf("%s/repos/%s/pulls/%d", c.API, repo, number)
	if err := c.json("the pull request", prURL, &pull); err != nil {
		return "", err
	}
	if pull.Head.SHA != sha {
		return fmt.Sprintf("the pull request head is %s, not the checked %s", pull.Head.SHA, sha), nil
	}
	files, err := pages[struct {
		Filename         string `json:"filename"`
		Status           string `json:"status"`
		PreviousFilename string `json:"previous_filename"`
	}](c, "the pull request's files", prURL+"/files")
	if err != nil {
		return "", err
	}
	commits, err := pages[struct{ Commit struct{ Message string } }](c, "the pull request's commits", prURL+"/commits")
	if err != nil {
		return "", err
	}
	facts := Facts{}
	var others []string
	for _, f := range files {
		facts.Changed = append(facts.Changed, File{f.Filename, f.Status, f.PreviousFilename})
		if f.Filename != ManifestPath {
			others = append(others, f.Filename)
		}
	}
	for _, commit := range commits {
		facts.Messages = append(facts.Messages, commit.Commit.Message)
	}
	if facts.OldManifest, err = c.raw(repo, ManifestPath, pull.Base.SHA); err != nil {
		return "", err
	}
	if facts.NewManifest, err = c.raw(repo, ManifestPath, sha); err != nil {
		return "", err
	}
	if len(others) == 1 {
		text, err := c.raw(repo, others[0], sha)
		if err != nil {
			return "", err
		}
		s := string(text)
		facts.ChangeText = &s
	}
	if err := c.release(&facts); err != nil {
		return "", err
	}
	return Reason(facts), nil
}

// release fills in what the suite's release says. A release that was read and has no manifest.json leaves Published
// empty, and Reason words it; a read that failed is an error. An unreadable new manifest names no release: Reason words
// that too.
func (c Checker) release(f *Facts) error {
	next, err := parseManifest(f.NewManifest, "the new manifest")
	if err != nil {
		return nil
	}
	var release struct {
		Author login `json:"author"`
		Assets []struct {
			Name     string `json:"name"`
			URL      string `json:"url"`
			Uploader login  `json:"uploader"`
		} `json:"assets"`
	}
	data, err := c.get(request{what: fmt.Sprintf("the release %s of %s", next.Suite, SuiteRepo),
		url:    fmt.Sprintf("%s/repos/%s/releases/tags/%s", c.API, SuiteRepo, url.PathEscape(next.Suite)),
		accept: "application/vnd.github+json", retryNotFound: true})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return fmt.Errorf("the release %s of %s: %v", next.Suite, SuiteRepo, err)
	}
	f.ReleaseAuthor = release.Author.Login
	for _, asset := range release.Assets {
		if asset.Name == "manifest.json" {
			f.AssetUploader = asset.Uploader.Login
			f.Published, err = c.get(request{what: fmt.Sprintf("the manifest.json of release %s", next.Suite),
				url: asset.URL, accept: "application/octet-stream", retryNotFound: true})
			return err
		}
	}
	return nil
}
