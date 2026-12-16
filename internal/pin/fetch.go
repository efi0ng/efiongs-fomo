package pin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitHubAPI is the address of GitHub's API.
const GitHubAPI = "https://api.github.com"

// Checker reads a pull request and its release from GitHub and judges it. API is the server's address (a test gives
// its own, on 127.0.0.1); Token, when set, goes to the API but never to the release asset.
type Checker struct {
	API, Token string
	Client     *http.Client
}

// NewChecker reads from GitHub's API.
func NewChecker(token string) Checker {
	return Checker{API: GitHubAPI, Token: token, Client: &http.Client{Timeout: 60 * time.Second}}
}

func (c Checker) get(rawURL, accept string, auth bool) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "fomo-pin-check")
	// The release asset redirects to signed storage, which may refuse an Authorization header.
	if auth && c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", rawURL, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (c Checker) json(rawURL string, into any) error {
	data, err := c.get(rawURL, "application/vnd.github+json", true)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

// pages reads every page of a list, 100 to a page, until one is short.
func pages[T any](c Checker, rawURL string) ([]T, error) {
	var items []T
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	for page := 1; ; page++ {
		var batch []T
		if err := c.json(fmt.Sprintf("%s%sper_page=100&page=%d", rawURL, sep, page), &batch); err != nil {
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
	return c.get(fmt.Sprintf("%s/repos/%s/contents/%s?ref=%s", c.API, repo, escaped, url.QueryEscape(ref)), "application/vnd.github.raw+json", true)
}

type login struct {
	Login string `json:"login"`
}

// Check judges pull request number of repo at head commit sha: "" when it is a pure pin, else the reason. Any error is
// a reason (it fails closed).
func (c Checker) Check(repo string, number int, sha string) string {
	why, err := c.check(repo, number, sha)
	if err != nil {
		return fmt.Sprintf("could not read the pull request: %v", err)
	}
	return why
}

func (c Checker) check(repo string, number int, sha string) (string, error) {
	var pull struct {
		Head struct{ SHA string }
		Base struct{ SHA string }
	}
	prURL := fmt.Sprintf("%s/repos/%s/pulls/%d", c.API, repo, number)
	if err := c.json(prURL, &pull); err != nil {
		return "", err
	}
	if pull.Head.SHA != sha {
		return fmt.Sprintf("the pull request head is %s, not the checked %s", pull.Head.SHA, sha), nil
	}
	files, err := pages[struct {
		Filename         string `json:"filename"`
		Status           string `json:"status"`
		PreviousFilename string `json:"previous_filename"`
	}](c, prURL+"/files")
	if err != nil {
		return "", err
	}
	commits, err := pages[struct{ Commit struct{ Message string } }](c, prURL+"/commits")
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
	c.release(&facts)
	return Reason(facts), nil
}

// release fills in what the suite's release says. Whatever is missing (no release, no asset, an unreadable manifest)
// stays empty, and Reason words it.
func (c Checker) release(f *Facts) {
	next, err := parseManifest(f.NewManifest, "the new manifest")
	if err != nil {
		return
	}
	var release struct {
		Author login `json:"author"`
		Assets []struct {
			Name     string `json:"name"`
			URL      string `json:"url"`
			Uploader login  `json:"uploader"`
		} `json:"assets"`
	}
	if c.json(fmt.Sprintf("%s/repos/%s/releases/tags/%s", c.API, SuiteRepo, url.PathEscape(next.Suite)), &release) != nil {
		return
	}
	f.ReleaseAuthor = release.Author.Login
	for _, asset := range release.Assets {
		if asset.Name == "manifest.json" {
			f.AssetUploader = asset.Uploader.Login
			if data, err := c.get(asset.URL, "application/octet-stream", false); err == nil {
				f.Published = data
			}
			return
		}
	}
}
