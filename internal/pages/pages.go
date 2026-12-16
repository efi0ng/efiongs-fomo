package pages

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const pushTries = 5

// A push git refuses because another publisher got there first says one of these.
var refused = []string{"rejected", "non-fast-forward", "fetch first"}

// Client publishes to the repository the settings found from Dir upward name.
type Client struct {
	Dir string

	beforePush func() // a test's hook: another publisher lands between the clone and the push
}

// Publish copies file to ISSUE/NAME and returns its link. An error that is a *NotPublished carries the file's path.
func (c *Client) Publish(file, to string) (string, error) {
	parts, err := ParseName(to, true)
	if err != nil {
		return "", err
	}
	issue, name := parts[0], parts[1]
	if !hasKind(sourceSuffix(file)) {
		return "", RequestError(fmt.Sprintf("%s: only %s pages", pyRepr(filepath.Base(file)), onlyKinds()))
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return "", RequestError("no such file: " + file)
	}
	out, err := c.publish(file, issue, name)
	var np *NotPublished
	if errors.As(err, &np) {
		np.Path = absolute(file)
	}
	return out, err
}

func (c *Client) publish(file, issue, name string) (string, error) {
	s, err := Load(c.Dir)
	if err != nil {
		return "", err
	}
	team, err := teamOf(s, issue)
	if err != nil {
		return "", err
	}
	dest := path.Join(team, issue, name)
	err = c.change(s, "Publish "+dest, dest, func(work string) error {
		if err := refuseLinks(work, dest); err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err == nil {
			target := filepath.Join(work, filepath.FromSlash(dest))
			if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
				err = os.WriteFile(target, data, 0o644)
			}
		}
		if err != nil {
			return notPublished("cannot copy the page: %s", osReason(err))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return link(s, team, issue, name), nil
}

// Remove deletes ISSUE/NAME and returns the line to print.
func (c *Client) Remove(to string) (string, error) {
	parts, err := ParseName(to, true)
	if err != nil {
		return "", err
	}
	issue, name := parts[0], parts[1]
	s, err := Load(c.Dir)
	if err != nil {
		return "", err
	}
	team, err := teamOf(s, issue)
	if err != nil {
		return "", err
	}
	dest := path.Join(team, issue, name)
	err = c.change(s, "Remove "+dest, dest, func(work string) error {
		if err := refuseLinks(work, dest); err != nil {
			return err
		}
		target := filepath.Join(work, filepath.FromSlash(dest))
		if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
			return RequestError("no such page: " + dest)
		}
		if err := os.Remove(target); err != nil {
			return notPublished("cannot remove the page: %s", osReason(err))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return "Removed " + link(s, team, issue, name), nil
}

// List returns the links, sorted, of the settings team's pages, or of one issue's.
func (c *Client) List(issue string) ([]string, error) {
	var where []string
	if issue != "" {
		parts, err := ParseName(issue, false)
		if err != nil {
			return nil, err
		}
		where = parts
	}
	s, err := Load(c.Dir)
	if err != nil {
		return nil, err
	}
	team := s.Team
	if len(where) > 0 {
		if team, err = teamOf(s, where[0]); err != nil {
			return nil, err
		}
	}
	var links []string
	err = withClone(s, func(work string) error {
		top := filepath.Join(work, team)
		root := filepath.Join(append([]string{top}, where...)...)
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				rel, _ := filepath.Rel(top, p)
				links = append(links, s.Base+"/"+team+"/"+filepath.ToSlash(rel))
			}
			return nil
		})
		return nil
	})
	sort.Strings(links)
	return links, err
}

func withClone(s *Settings, f func(work string) error) error {
	tmp, err := os.MkdirTemp("", "pages-")
	if err != nil {
		return notPublished("cannot make a work folder: %s", osReason(err))
	}
	defer os.RemoveAll(tmp)
	work := filepath.Join(tmp, "work")
	if err := mustGit(s, tmp, "clone", "--quiet", "--depth", "1", "--", s.Repository, work); err != nil {
		return err
	}
	return f(work)
}

// change clones, lets edit change the files, commits and pushes; a refused push starts again on the newer copy and
// is never forced.
func (c *Client) change(s *Settings, message, dest string, edit func(work string) error) error {
	for range pushTries {
		done, err := c.attempt(s, message, dest, edit)
		if err != nil || done {
			return err
		}
	}
	return notPublished("push refused %d times: others publish at the same time", pushTries)
}

func (c *Client) attempt(s *Settings, message, dest string, edit func(work string) error) (done bool, err error) {
	err = withClone(s, func(work string) error {
		if err := edit(work); err != nil {
			return err
		}
		if err := mustGit(s, work, "add", "-A", "--", dest); err != nil {
			return err
		}
		if r, err := git(s, work, "diff", "--cached", "--quiet"); err != nil {
			return err
		} else if r.code == 0 {
			done = true // unchanged: nothing to commit
			return nil
		}
		if err := mustGit(s, work, "commit", "--quiet", "-m", message, "--", dest); err != nil {
			return err
		}
		if c.beforePush != nil {
			c.beforePush()
		}
		r, err := git(s, work, "push", "--quiet", "origin", "HEAD")
		if err != nil {
			return err
		}
		if r.code == 0 {
			done = true
			return nil
		}
		for _, word := range refused {
			if strings.Contains(r.stderr, word) {
				return nil
			}
		}
		why := scrub(s, r.stderr)
		if why == "" {
			why = strconv.Itoa(r.code)
		}
		return notPublished("git push failed: %s", why)
	})
	return done, err
}

// refuseLinks refuses a link along the destination in the clone: it would let a page be written or removed elsewhere.
func refuseLinks(work, dest string) error {
	here := ""
	for _, p := range strings.Split(dest, "/") {
		here = path.Join(here, p)
		if info, err := os.Lstat(filepath.Join(work, filepath.FromSlash(here))); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return notPublished("%s in the pages repository is a link; nothing was changed", here)
		}
	}
	return nil
}

// sourceSuffix is a file name's last dot and what follows, as Python's Path.suffix: none for ".html" or "a.".
func sourceSuffix(file string) string {
	name := filepath.Base(file)
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		return name[i:]
	}
	return ""
}

func absolute(file string) string {
	abs, err := filepath.Abs(file)
	if err != nil {
		return file
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// osReason is an OS error without the operation and path Go adds.
func osReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
