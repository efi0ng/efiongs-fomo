package pkgcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A path to a skill's file that is not there, or an agent that names a skill's folder instead of loading the skill by
// name, breaks a harness without a word.

const bundledPath = `(?:references|scripts)/[\pL\pN_./-]*[\pL\pN_]/?`

// bundled finds a skill's name with the path after it if it has one, or a path with no skill in front. The second kind
// must not follow a word character or one of / . < - (checked by hand: the engine has no lookbehind).
var bundled = regexp.MustCompile(`(efiongs-fomo-[a-z-]*[a-z])(?:/(` + bundledPath + `))?|(` + bundledPath + `)`)

// folderNamed finds a skill's folder named by a placeholder or by where a harness keeps it.
var folderNamed = regexp.MustCompile(`<efiongs-fomo[^>]*>|skill's folder|\.(?:claude|opencode|pi|skillshare)/|\.\./`)

// blockedBefore reports whether a bare path may not start after r.
func blockedBefore(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_/.<-", r)
}

// unresolved is the bundled-file paths in text that name no file under skills. A path with no skill in front belongs to
// ownSkill; an agent has none, so a bare path in it is unresolved.
func unresolved(text, skills, ownSkill string) []string {
	var missing []string
	for from := 0; from < len(text); {
		loc := bundled.FindStringSubmatchIndex(text[from:])
		if loc == nil {
			break
		}
		start := from + loc[0]
		group := func(i int) string {
			if loc[2*i] < 0 {
				return ""
			}
			return text[from+loc[2*i] : from+loc[2*i+1]]
		}
		skill, path := group(1), group(2)
		if bare := group(3); bare != "" {
			if r, _ := utf8.DecodeLastRuneInString(text[:start]); start > 0 && blockedBefore(r) {
				from = start + 1
				continue
			}
			skill, path = ownSkill, bare
		}
		from += loc[1]
		if path == "" {
			continue
		}
		if skill == "" {
			missing = append(missing, "a bare "+path+" in an agent")
		} else if _, err := os.Stat(filepath.Join(skills, skill, filepath.FromSlash(strings.TrimSuffix(path, "/")))); err != nil {
			missing = append(missing, skill+"/"+path)
		}
	}
	return missing
}

// bundledProblems checks every markdown file of the skills (the examples left out: they are samples of another
// project's text, with paths of its own) and every agent file against the skills folder.
func bundledProblems(root string, agentFiles []string) []string {
	skills := filepath.Join(root, "skills")
	var problems []string
	var files []string
	filepath.WalkDir(skills, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		rel, _ := filepath.Rel(skills, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > 1 && !slices.Contains(parts, "examples") {
			files = append(files, path)
		}
		return nil
	})
	for _, path := range append(files, agentFiles...) {
		data, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", relative(root, path), err))
			continue
		}
		own := ""
		if rel, err := filepath.Rel(skills, path); err == nil && !strings.HasPrefix(rel, "..") {
			own = strings.Split(filepath.ToSlash(rel), "/")[0]
		}
		for _, m := range unresolved(string(data), skills, own) {
			problems = append(problems, fmt.Sprintf("%s: no such bundled file: %s", relative(root, path), m))
		}
		if own == "" {
			for _, m := range folderNamed.FindAllString(string(data), -1) {
				problems = append(problems, fmt.Sprintf("%s: names a skill folder: %s", relative(root, path), m))
			}
		}
	}
	return problems
}

func relative(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
