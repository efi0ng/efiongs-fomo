package githubapp

import (
	"context"
	"fmt"
)

// Commit is a commit of a pull request as its limits read it: parents and tree are what tell an update merge.
type Commit struct {
	SHA     string
	Parents []string
	Tree    string
	Message string
}

// PullCommits are the pull request's commits (those the base does not have), in no order the caller may rely on.
func (c *Client) PullCommits(ctx context.Context, number int) ([]Commit, error) {
	rows, err := getAll[struct {
		SHA     string `json:"sha"`
		Parents []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
		Commit struct {
			Message string `json:"message"`
			Tree    struct {
				SHA string `json:"sha"`
			} `json:"tree"`
		} `json:"commit"`
	}](ctx, c, fmt.Sprintf("/repos/%s/pulls/%d/commits", c.Repo, number))
	if err != nil {
		return nil, err
	}
	commits := make([]Commit, len(rows))
	for i, row := range rows {
		commits[i] = Commit{SHA: row.SHA, Tree: row.Commit.Tree.SHA, Message: row.Commit.Message}
		for _, p := range row.Parents {
			commits[i].Parents = append(commits[i].Parents, p.SHA)
		}
	}
	return commits, nil
}

// PullFile is one file of a pull request's diff: GitHub's status (added, modified, removed, renamed, ...) and, for a
// rename, the name it had.
type PullFile struct {
	Name     string
	Status   string
	Previous string
}

// PullFiles are the files the pull request changes against its base.
func (c *Client) PullFiles(ctx context.Context, number int) ([]PullFile, error) {
	rows, err := getAll[struct {
		Filename string `json:"filename"`
		Status   string `json:"status"`
		Previous string `json:"previous_filename"`
	}](ctx, c, fmt.Sprintf("/repos/%s/pulls/%d/files", c.Repo, number))
	if err != nil {
		return nil, err
	}
	files := make([]PullFile, len(rows))
	for i, row := range rows {
		files[i] = PullFile{Name: row.Filename, Status: row.Status, Previous: row.Previous}
	}
	return files, nil
}

// OnBranch says the commit is in the branch's history (the branch is at it, or ahead of it).
func (c *Client) OnBranch(ctx context.Context, sha, branch string) (bool, error) {
	var compared struct {
		Status string `json:"status"`
	}
	err := c.getCached(ctx, fmt.Sprintf("/repos/%s/compare/%s...%s?per_page=1", c.Repo, sha, branch), &compared)
	return compared.Status == "ahead" || compared.Status == "identical", err
}

// MergePull merges the pull request with a merge commit, only while its head is still sha: GitHub refuses the call when
// a push moved it. The caller has checked every rule the App's bypass may skip.
func (c *Client) MergePull(ctx context.Context, number int, sha, title string) error {
	return c.call(ctx, "PUT", fmt.Sprintf("/repos/%s/pulls/%d/merge", c.Repo, number),
		map[string]any{"merge_method": "merge", "sha": sha, "commit_title": title}, nil)
}
