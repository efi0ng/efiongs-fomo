package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// toolNames are the folders under cmd/.
func toolNames(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "cmd"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// readTools reads each tool's version.go and CHANGELOG.md (missing: empty).
func readTools(root string) (map[string]Tool, error) {
	names, err := toolNames(root)
	if err != nil {
		return nil, err
	}
	tools := map[string]Tool{}
	for _, name := range names {
		source, err := os.ReadFile(filepath.Join(root, "cmd", name, "version.go"))
		if err != nil {
			return nil, err
		}
		version, err := readVersion(string(source))
		if err != nil {
			return nil, fmt.Errorf("cmd/%s/%w", name, err)
		}
		changelog, err := os.ReadFile(filepath.Join(root, "cmd", name, "CHANGELOG.md"))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		tools[name] = Tool{Version: version, Changelog: string(changelog)}
	}
	return tools, nil
}

// readChanges reads changes/<tool>/*.md.
func readChanges(root string) (map[string][]Change, error) {
	paths, err := filepath.Glob(filepath.Join(root, "changes", "*", "*.md"))
	if err != nil {
		return nil, err
	}
	changes := map[string][]Change{}
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		tool := filepath.Base(filepath.Dir(path))
		changes[tool] = append(changes[tool], Change{Name: filepath.Base(path), Content: string(content)})
	}
	return changes, nil
}

// prepareSuite gathers the facts (files and tags), lets Plan decide and writes the result.
func prepareSuite(root, date, messageFile, tagMessageFile string) (string, error) {
	tools, err := readTools(root)
	if err != nil {
		return "", err
	}
	changes, err := readChanges(root)
	if err != nil {
		return "", err
	}
	out, err := command.New("git", "-C", root, "tag", "--list", "v0.*").Output()
	if err != nil {
		return "", fmt.Errorf("git tag --list: %w", err)
	}
	release, err := Plan(tools, changes, date, strings.Fields(string(out)))
	if err != nil {
		return "", err
	}
	for name, raised := range release.Tools {
		dir := filepath.Join(root, "cmd", name)
		source, err := os.ReadFile(filepath.Join(dir, "version.go"))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "version.go"), []byte(writeVersion(string(source), raised.Version)), 0o644); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(raised.Changelog), 0o644); err != nil {
			return "", err
		}
		for _, change := range changes[name] {
			if err := os.Remove(filepath.Join(root, "changes", name, change.Name)); err != nil {
				return "", err
			}
		}
	}
	if err := os.WriteFile(messageFile, []byte(release.CommitMessage()), 0o644); err != nil {
		return "", err
	}
	return release.Tag, os.WriteFile(tagMessageFile, []byte(release.TagMessage()), 0o644)
}
