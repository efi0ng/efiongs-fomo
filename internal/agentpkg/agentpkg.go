// Package agentpkg gets the workflow package: it lists the release tags of the package repository, picks one and
// clones it, anonymously and shallow, into a cache folder. Only a vX.Y.Z tag is a release; a branch is fetched only
// when the caller asks for it by hand (AllowRef).
package agentpkg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
)

// DefaultRepo is where the workflow package is published.
const DefaultRepo = "https://github.com/efi0ng/efiongs-fomo-agents"

const gitTimeout = 2 * time.Minute

var refRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// Package is one fetched copy of the package.
type Package struct {
	Dir      string // the clone
	Ref      string // the tag or ref it is at
	Released bool   // Ref is a vX.Y.Z release
	Latest   bool   // the release was picked because no tag was named
	Commit   string // the commit the ref points at
}

// git runs git with no credential helper and no prompt: the clone is anonymous, so a private or missing repository
// fails instead of asking.
func git(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	full := append([]string{"-c", "credential.helper=", "-c", "http.extraHeader="}, args...)
	cmd := command.Context(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "SSH_ASKPASS=true")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// Tags lists the vX.Y.Z release tags of repo, lowest first.
func Tags(repo string) ([]string, error) {
	out, err := git("", "ls-remote", "--tags", "--refs", repo)
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, line := range strings.Split(string(out), "\n") {
		if _, ref, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			if tag := strings.TrimPrefix(ref, "refs/tags/"); agentconf.TagRe.MatchString(tag) {
				tags = append(tags, tag)
			}
		}
	}
	sort.Slice(tags, func(i, j int) bool { return slices.Compare(number(tags[i]), number(tags[j])) < 0 })
	return tags, nil
}

// number orders tags by their numbers, not as text (v1.10.0 is above v1.9.0).
func number(tag string) []int {
	var n []int
	for _, part := range strings.Split(tag[1:], ".") {
		v, _ := strconv.Atoi(part)
		n = append(n, v)
	}
	return n
}

// Resolve names the tag to place: the highest release meeting req, which is the highest release when req asks for any.
// A requirement nothing meets is refused with the releases the repository has.
func Resolve(repo string, req agentconf.Requirement) (tag string, latest bool, err error) {
	tags, err := Tags(repo)
	if err != nil {
		return "", false, err
	}
	for i := len(tags) - 1; i >= 0; i-- {
		if req.Matches(tags[i]) {
			return tags[i], req.Latest(), nil
		}
	}
	list := strings.Join(tags, ", ")
	if want, exact := req.Exact(); exact {
		return "", false, NoMatch{fmt.Sprintf("unknown package tag %s (releases: %s)", want, list)}
	}
	if req.Latest() {
		return "", false, NoMatch{"the package repository has no release tag vX.Y.Z yet"}
	}
	return "", false, NoMatch{fmt.Sprintf("no package release meets %s (releases: %s)", req, list)}
}

// NoMatch is the error of a requirement the repository's releases do not meet, as opposed to a repository that could
// not be listed.
type NoMatch struct{ msg string }

func (n NoMatch) Error() string { return n.msg }

// FactoryRange reads the Factory's range file from the main branch of repo, by a shallow anonymous clone into a
// temporary folder that is removed again. A repository, branch or file that cannot be read is an error with the reason.
func FactoryRange(repo string) (string, error) {
	tmp, err := os.MkdirTemp("", "fomo-range-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	clone := filepath.Join(tmp, "clone")
	if _, err := git("", "clone", "--quiet", "--depth", "1", "--branch=main", repo, clone); err != nil {
		return "", fmt.Errorf("cannot read the Factory's range from main of %s: %w", repo, err)
	}
	data, err := os.ReadFile(filepath.Join(clone, agentconf.FactoryRangeFile))
	if err != nil {
		return "", fmt.Errorf("cannot read the Factory's range from main of %s: %w", repo, err)
	}
	r, err := agentconf.ParseFactoryRange(string(data))
	if err != nil {
		return "", fmt.Errorf("the Factory's range on main of %s: %w", repo, err)
	}
	return r, nil
}

// cacheDir is where repo at ref is cloned: cache/<short hash of repo>-<ref>, so another repository with the same tag
// is not mixed up.
func cacheDir(repo, ref, cache string) string {
	sum := sha256.Sum256([]byte(repo))
	return filepath.Join(cache, hex.EncodeToString(sum[:4])+"-"+strings.ReplaceAll(ref, "/", "_"))
}

// Cached returns a release already cloned into cache, with no network call. A release is cloned into a temporary
// folder and renamed when complete, so a folder under its final name is whole.
func Cached(repo, tag, cache string) (Package, bool) {
	dir := cacheDir(repo, tag, cache)
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return Package{}, false
	}
	touch(dir)
	return Package{Dir: dir, Ref: tag, Released: true, Commit: headCommit(dir)}, true
}

// touch marks a release folder as used now: Prune never removes one used within the last hour.
func touch(dir string) {
	now := time.Now()
	os.Chtimes(dir, now, now)
}

func headCommit(dir string) string {
	out, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Fetch clones repo at ref into the cache. A release tag already cloned is reused (a tag does not move); any other
// ref is cloned afresh. The clone goes into a temporary folder that is renamed when git has finished, so a fetch cut
// off leaves nothing a later run takes for a release.
func Fetch(repo, ref, cache string) (Package, error) {
	released := agentconf.TagRe.MatchString(ref)
	if !released && !refRe.MatchString(ref) {
		return Package{}, fmt.Errorf("%q is not a usable ref", ref)
	}
	if released {
		if pkg, ok := Cached(repo, ref, cache); ok {
			return pkg, nil
		}
	}
	dir := cacheDir(repo, ref, cache)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return Package{}, err
	}
	removeStaleFetches(cache)
	tmp, err := os.MkdirTemp(cache, ".fetch-")
	if err != nil {
		return Package{}, err
	}
	defer os.RemoveAll(tmp)
	clone := filepath.Join(tmp, "clone")
	if _, err := git("", "clone", "--quiet", "--depth", "1", "--branch="+ref, repo, clone); err != nil {
		return Package{}, err
	}
	if released {
		// Another run may have finished while this one cloned; a complete release is the same whoever placed it.
		if pkg, ok := Cached(repo, ref, cache); ok {
			return pkg, nil
		}
	}
	if !released {
		// A branch is cloned afresh every time. A release folder is never removed: a complete one may be another run's.
		if err := os.RemoveAll(dir); err != nil {
			return Package{}, err
		}
	} else {
		clearCutOff(dir, tmp)
	}
	if err := os.Rename(clone, dir); err != nil {
		if released {
			if pkg, ok := Cached(repo, ref, cache); ok {
				return pkg, nil
			}
		}
		return Package{}, err
	}
	touch(dir)
	return Package{Dir: dir, Ref: ref, Released: released, Commit: headCommit(dir)}, nil
}

// clearCutOff removes a cut-off clone an older version left under the final name of a release. Checking and then
// removing is racy: a concurrent fetch may place its complete release in between, and deleting that loses it. So
// the folder is first moved into this fetch's own temporary folder (one atomic step), and moved back if it turns
// out to be complete.
func clearCutOff(dir, tmp string) {
	if _, err := os.Lstat(dir); err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		return
	}
	aside := filepath.Join(tmp, "cut-off")
	if err := os.Rename(dir, aside); err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(aside, "package.json")); err == nil {
		os.Rename(aside, dir) // completed in between: put it back; a failure leaves the Cached fallback
		return
	}
	os.RemoveAll(aside)
}

// removeStaleFetches clears the temporary folders of fetches that were killed; a running fetch is far younger.
func removeStaleFetches(cache string) {
	old, _ := filepath.Glob(filepath.Join(cache, ".fetch-*"))
	for _, d := range old {
		if info, err := os.Stat(d); err == nil && time.Since(info.ModTime()) > time.Hour {
			os.RemoveAll(d)
		}
	}
}

// Layout is what package.json says the package holds: the skills to place (the optional ones are left out of it) and
// the agent folders.
type Layout struct {
	Skills    []string // folders, relative to the package
	AgentDirs []string
}

// ReadLayout reads package.json of a fetched package: the `fomo` key, or, where it is absent, the `pi` key that
// packages released before it carry (a manifest name only; nothing runs PI).
func ReadLayout(dir string) (Layout, error) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return Layout{}, err
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Layout{}, fmt.Errorf("package.json: %w", err)
	}
	// A present key is the layout (a null one names nothing); the older key is decoded only when `fomo` is absent.
	var l Layout
	if raw, ok := manifest["fomo"]; ok {
		var fomo struct {
			Skills []string `json:"skills"`
			Agents []string `json:"agents"`
		}
		if err := json.Unmarshal(raw, &fomo); err != nil {
			return Layout{}, fmt.Errorf("package.json: fomo: %w", err)
		}
		l = Layout{Skills: fomo.Skills, AgentDirs: fomo.Agents}
	} else if raw, ok := manifest["pi"]; ok {
		var pi struct {
			Skills    []string `json:"skills"`
			Subagents struct {
				Agents []string `json:"agents"`
			} `json:"subagents"`
		}
		if err := json.Unmarshal(raw, &pi); err != nil {
			return Layout{}, fmt.Errorf("package.json: pi: %w", err)
		}
		l = Layout{Skills: pi.Skills, AgentDirs: pi.Subagents.Agents}
	}
	if len(l.Skills) == 0 || len(l.AgentDirs) == 0 {
		return Layout{}, fmt.Errorf("package.json names no skills or no agents")
	}
	return l, nil
}

// renameDir is os.Rename; a test gives one that refuses.
var renameDir = os.Rename

// Prune keeps at most keep releases of repo in the cache: the placed one (placedDir), any used within the last hour
// (Cached and Fetch touch the folder), then the newest others. It removes the rest of the release folders of repo.
// A release is renamed to a .fetch-trash- folder before it is removed, so its name holds a whole release or nothing,
// never a half-deleted one another run could reuse; a folder that cannot be renamed is kept. Folders of other
// repositories and branch clones (--ref, which are not releases) are left alone. It also clears stale .fetch-* folders
// (trash included). It never fails: what it could not remove comes back as warning lines.
func Prune(repo, cache, placedDir string, keep int) (warnings []string) {
	removeStaleFetches(cache)
	prefix := filepath.Base(cacheDir(repo, "", cache))
	entries, err := os.ReadDir(cache)
	if err != nil {
		return []string{fmt.Sprintf("warning: cache %s not pruned: %v", cache, err)}
	}
	type release struct {
		dir    string
		v      [3]int
		recent bool
	}
	var found []release
	for _, e := range entries {
		m := agentconf.TagRe.FindStringSubmatch(strings.TrimPrefix(e.Name(), prefix))
		if !e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || m == nil {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		info, err := e.Info()
		found = append(found, release{filepath.Join(cache, e.Name()), v, err != nil || time.Since(info.ModTime()) < time.Hour})
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i].v, found[j].v
		return a[0] > b[0] || a[0] == b[0] && (a[1] > b[1] || a[1] == b[1] && a[2] > b[2])
	})
	left := keep
	for _, r := range found {
		if r.dir == placedDir || r.recent {
			left--
		}
	}
	for _, r := range found {
		if r.dir == placedDir || r.recent {
			continue
		}
		if left > 0 {
			left--
			continue
		}
		trash := filepath.Join(cache, ".fetch-trash-"+filepath.Base(r.dir))
		if err := renameDir(r.dir, trash); err != nil {
			warnings = append(warnings, fmt.Sprintf("warning: old release %s not removed from the cache: %v", filepath.Base(r.dir), err))
			continue
		}
		if err := os.RemoveAll(trash); err != nil {
			warnings = append(warnings, fmt.Sprintf("warning: old release %s not fully removed from the cache: %v; the next install clears it", filepath.Base(r.dir), err))
		}
	}
	return warnings
}
