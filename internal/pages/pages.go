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
	Env Env // the machine the settings are read from; the zero value is this process

	beforePush func() // a test's hook: another publisher lands between the clone and the push
}

// Publish copies file to ISSUE/NAME and returns its link. An error that is a *NotPublished carries the file's path.
func (c *Client) Publish(file, to string) (string, error) {
	parts, err := ParseName(to, true)
	if err != nil {
		return "", err
	}
	issue, name := parts[0], parts[1]
	shown := pyPath(file)
	if !hasKind(sourceSuffix(file)) {
		return "", RequestError(fmt.Sprintf("%s: only %s pages", pyRepr(pyName(shown)), onlyKinds()))
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return "", RequestError("no such file: " + shown)
	}
	out, err := c.publish(file, issue, name)
	var np *NotPublished
	if errors.As(err, &np) {
		np.Path = absolute(file)
	}
	return out, err
}

func (c *Client) publish(file, issue, name string) (string, error) {
	s, err := LoadWith(c.Dir, c.Env)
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
	s, err := LoadWith(c.Dir, c.Env)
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
	s, err := LoadWith(c.Dir, c.Env) // the settings first, as the Python client: a bad issue name with no settings is exit 3
	if err != nil {
		return nil, err
	}
	var where []string
	if issue != "" {
		if where, err = ParseName(issue, false); err != nil {
			return nil, err
		}
	}
	team := s.Team
	if len(where) > 0 {
		if team, err = teamOf(s, where[0]); err != nil {
			return nil, err
		}
	}
	var links []string
	err = withClone(s, func(work string) error {
		// A link along team/issue would send the walk outside the clone: it lists nothing.
		if firstLink(work, append([]string{team}, where...)) != "" {
			return nil
		}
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
	if here := firstLink(work, strings.Split(dest, "/")); here != "" {
		return notPublished("%s in the pages repository is a link; nothing was changed", here)
	}
	return nil
}

// firstLink is the path, slash-separated from the clone, of the first link along parts, or "".
func firstLink(work string, parts []string) string {
	here := ""
	for _, p := range parts {
		here = path.Join(here, p)
		if info, err := os.Lstat(filepath.Join(work, filepath.FromSlash(here))); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return here
		}
	}
	return ""
}

// sourceSuffix is a file name's last dot and what follows, as Python's Path.suffix: none for ".html" or "a.".
func sourceSuffix(file string) string {
	name := filepath.Base(file)
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		return name[i:]
	}
	return ""
}

// pyPath is a path as Python's Path prints it: repeated separators and "." parts dropped, ".." kept, no trailing
// separator, "." for nothing, and exactly two leading slashes kept.
func pyPath(file string) string {
	slashed := filepath.ToSlash(file)
	lead := ""
	if strings.HasPrefix(slashed, "/") {
		lead = "/"
		if strings.HasPrefix(slashed, "//") && !strings.HasPrefix(slashed, "///") {
			lead = "//"
		}
	}
	var keep []string
	for _, part := range strings.Split(slashed, "/") {
		if part != "" && part != "." {
			keep = append(keep, part)
		}
	}
	if joined := lead + strings.Join(keep, "/"); joined != "" {
		return filepath.FromSlash(joined)
	}
	return "."
}

// pyName is Path.name of a pyPath: its last part, empty for "." and the root.
func pyName(shown string) string {
	if shown == "." || strings.Trim(shown, `/\`) == "" {
		return ""
	}
	return filepath.Base(shown)
}

// absolute resolves links as Python's Path.resolve: ".." follows the folder a link points to, not the text before it.
func absolute(file string) string {
	abs := file
	if !filepath.IsAbs(abs) {
		wd, err := os.Getwd()
		if err != nil {
			return file
		}
		abs = wd + string(filepath.Separator) + abs
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return filepath.Clean(abs)
}

// osReason is an OS error without the operation and path Go adds.
func osReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
