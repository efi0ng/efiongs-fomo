package pin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/manifest"
)

// File is one file of the pull request.
type File struct{ Name, Status, Previous string }

// Facts are what the judge reads: the pull request and the published release, however they were fetched.
type Facts struct {
	Changed       []File
	OldManifest   []byte // the pin on the base
	NewManifest   []byte // the pin on the head
	ChangeText    *string
	Messages      []string // every commit's message
	Published     []byte   // the manifest.json of the release the new pin names; nil: none
	ReleaseAuthor string   // "": none
	AssetUploader string   // "": none
}

// parseManifest reads a suite manifest: an object with a string suite and an object tools.
func parseManifest(data []byte, what string) (*manifest.Manifest, error) {
	var top map[string]json.RawMessage
	var suite string
	if json.Unmarshal(data, &top) != nil || json.Unmarshal(top["suite"], &suite) != nil || !bytes.HasPrefix(bytes.TrimSpace(top["tools"]), []byte("{")) {
		return nil, fmt.Errorf("%s is not a suite manifest", what)
	}
	var m manifest.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return &m, nil
}

// quote is a name as the reasons show it: 'name', or None when there is none.
func quote(s string) string {
	if s == "" {
		return "None"
	}
	return "'" + s + "'"
}

// Reason is why the pull request is not a pure pin, or "". A pure pin changes exactly the manifest and the change
// file of its suite; the manifest is byte for byte the one published with that release, which the release bot made and
// whose manifest it uploaded; the change file is added and the manifest modified; the change file and every commit are
// the text this package writes. Whatever cannot be read is not pure.
func Reason(f Facts) string {
	next, err := parseManifest(f.NewManifest, "the new manifest")
	if err != nil {
		return "could not read or compare the pin: " + err.Error()
	}
	old, err := parseManifest(f.OldManifest, "the old manifest")
	if err != nil {
		return "could not read or compare the pin: " + err.Error()
	}
	suite := next.Suite
	changeFile := ChangeFilePath(suite)
	names := make([]string, len(f.Changed))
	for i, file := range f.Changed {
		names[i] = file.Name
	}
	if len(names) != 2 || !slices.Contains(names, ManifestPath) || !slices.Contains(names, changeFile) {
		return "the changed files are not exactly the manifest and " + changeFile
	}
	for _, file := range f.Changed {
		wanted := "added"
		if file.Name == ManifestPath {
			wanted = "modified"
		}
		if file.Status != wanted || file.Previous != "" {
			renamed := ""
			if file.Previous != "" {
				renamed = " (renamed from " + file.Previous + ")"
			}
			return fmt.Sprintf("%s is '%s'%s, not %s", file.Name, file.Status, renamed, wanted)
		}
	}
	switch {
	case f.Published == nil:
		return fmt.Sprintf("suite %s has no published manifest.json", suite)
	case !bytes.Equal(f.NewManifest, f.Published):
		return fmt.Sprintf("the manifest is not byte for byte the manifest.json published for suite %s", suite)
	case f.ReleaseAuthor != ReleaseBot:
		return fmt.Sprintf("the release %s was made by %s, not %s", suite, quote(f.ReleaseAuthor), ReleaseBot)
	case f.AssetUploader != ReleaseBot:
		return fmt.Sprintf("the manifest.json of release %s was uploaded by %s, not %s", suite, quote(f.AssetUploader), ReleaseBot)
	case f.ChangeText == nil || *f.ChangeText != ChangeFileFor(old, next):
		return changeFile + " is not the change file built from the old and new manifests"
	case len(f.Messages) == 0:
		return "the pull request has no commits"
	}
	allowed := []string{CommitMessage(suite, false), CommitMessage(suite, true)}
	for _, message := range f.Messages {
		if !slices.Contains(allowed, strings.TrimSpace(message)+"\n") {
			first := ""
			if strings.TrimSpace(message) != "" {
				first, _, _ = strings.Cut(message, "\n")
			}
			return fmt.Sprintf("a commit message is not '%s' with at most the Card-checked line: '%s'", commitSubject(suite), first)
		}
	}
	return ""
}
