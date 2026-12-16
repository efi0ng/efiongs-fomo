package pin

import (
	"encoding/json"
	"github.com/efi0ng/efiongs-fomo/internal/manifest"
	"strings"
	"testing"
)

const suite = "v0.20261215.1"

func manifestOf(suite string, versions ...string) map[string]any {
	tools := map[string]any{}
	for i := 0; i+1 < len(versions); i += 2 {
		tools[versions[i]] = map[string]any{"version": versions[i+1]}
	}
	return map[string]any{"suite": suite, "tools": tools}
}

func raw(m map[string]any) []byte {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		panic(err)
	}
	return data
}

var oldManifest = manifestOf("v0.20261214.3", "cistore", "0.6.0", "fomo", "1.1.0")

func files(names ...string) []File {
	var out []File
	for _, name := range names {
		status := "added"
		if name == ManifestPath {
			status = "modified"
		}
		out = append(out, File{Name: name, Status: status})
	}
	return out
}

// pure is the facts of a pure pin of the moves from oldManifest to next; a test changes one thing.
func pure(next map[string]any) Facts {
	newBytes := raw(next)
	text := ChangeFileFor(mustParse(raw(oldManifest)), mustParse(newBytes))
	suite := next["suite"].(string)
	return Facts{
		Changed: files(ManifestPath, ChangeFilePath(suite)), OldManifest: raw(oldManifest), NewManifest: newBytes,
		ChangeText: &text, Messages: []string{CommitMessage(suite, false)}, Published: newBytes,
		ReleaseAuthor: ReleaseBot, AssetUploader: ReleaseBot,
	}
}

func mustParse(data []byte) *manifest.Manifest {
	m, err := parseManifest(data, "m")
	if err != nil {
		panic(err)
	}
	return m
}

func TestAPurePinIsAccepted(t *testing.T) {
	f := pure(manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0"))
	if why := Reason(f); why != "" {
		t.Fatal(why)
	}
	f.Messages = []string{CommitMessage(suite, false), CommitMessage(suite, true)}
	if why := Reason(f); why != "" {
		t.Errorf("both messages: %s", why)
	}
}

func TestTheChangeFileIsMajorWhenAToolMovesMajor(t *testing.T) {
	major := manifestOf(suite, "cistore", "1.0.0", "fomo", "1.2.0")
	text := ChangeFileFor(mustParse(raw(oldManifest)), mustParse(raw(major)))
	if !strings.HasPrefix(text, "MAJOR\n\nsuite v0.20261214.3 -> "+suite+"\n") || !strings.Contains(text, "cistore 0.6.0 -> 1.0.0  MAJOR") {
		t.Errorf("got %q", text)
	}
	if got := ChangeFileFor(mustParse(raw(oldManifest)), mustParse(raw(manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0")))); !strings.HasPrefix(got, "PATCH\n") {
		t.Errorf("got %q", got)
	}
	f := pure(major)
	patch := ChangeFileFor(mustParse(raw(oldManifest)), mustParse(raw(manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0"))))
	f.ChangeText = &patch
	if why := Reason(f); !strings.Contains(why, "change file") {
		t.Errorf("a major move written as patch: %q", why)
	}
}

func TestEachRefusalCarriesItsReason(t *testing.T) {
	next := manifestOf(suite, "cistore", "0.7.0", "fomo", "1.2.0")
	text := func(s string) *string { return &s }
	for name, c := range map[string]struct {
		change func(*Facts)
		word   string
	}{
		"an extra file":           {func(f *Facts) { f.Changed = files(ManifestPath, ChangeFilePath(suite), "README.md") }, "changed files"},
		"no change file":          {func(f *Facts) { f.Changed = files(ManifestPath) }, "changed files"},
		"another suite's file":    {func(f *Facts) { f.Changed = files(ManifestPath, ChangeFilePath("v0.20261215.2")) }, "changed files"},
		"no published manifest":   {func(f *Facts) { f.Published = nil }, "no published"},
		"another release author":  {func(f *Facts) { f.ReleaseAuthor = "someone" }, "'someone'"},
		"no release author":       {func(f *Facts) { f.ReleaseAuthor = "" }, "None"},
		"another asset uploader":  {func(f *Facts) { f.AssetUploader = "someone" }, "uploaded by 'someone'"},
		"no asset uploader":       {func(f *Facts) { f.AssetUploader = "" }, "uploaded by None"},
		"another change file":     {func(f *Facts) { f.ChangeText = text("PATCH\n\nsomething else\n") }, "change file"},
		"no change file text":     {func(f *Facts) { f.ChangeText = nil }, "change file"},
		"a trailer in a message":  {func(f *Facts) { f.Messages = []string{CommitMessage(suite, false) + "\nPart of FOMO-99\n"} }, "commit message"},
		"another suite's message": {func(f *Facts) { f.Messages = []string{CommitMessage("v0.20261215.2", false)} }, "commit message"},
		"a second commit":         {func(f *Facts) { f.Messages = []string{CommitMessage(suite, false), "Another commit"} }, "commit message"},
		"another card line": {func(f *Facts) {
			f.Messages = []string{CommitMessage(suite, true) + "Card-checked: docs/map/release.md\n"}
		}, "commit message"},
		"no commits":                      {func(f *Facts) { f.Messages = nil }, "no commits"},
		"an old manifest that is no json": {func(f *Facts) { f.OldManifest = []byte("{not json") }, "could not read"},
		"a new manifest that is a list":   {func(f *Facts) { f.NewManifest = []byte("[]") }, "could not read"},
		"a new manifest that is no text":  {func(f *Facts) { f.NewManifest = []byte{0xff} }, "could not read"},
		"a manifest with null tools":      {func(f *Facts) { f.NewManifest = []byte(`{"suite":"v1","tools":null}`) }, "could not read"},
		"a manifest with a number suite":  {func(f *Facts) { f.NewManifest = []byte(`{"suite":1,"tools":{}}`) }, "could not read"},
		"a manifest one byte off":         {func(f *Facts) { f.Published = append(append([]byte{}, f.Published...), '\n') }, "byte for byte"},
		"a renamed change file":           {func(f *Facts) { f.Changed[1] = File{ChangeFilePath(suite), "renamed", "docs/other.md"} }, "renamed"},
		"a modified change file":          {func(f *Facts) { f.Changed[1].Status = "modified" }, "not added"},
		"an added manifest":               {func(f *Facts) { f.Changed[0].Status = "added" }, "not modified"},
		"the manifest twice":              {func(f *Facts) { f.Changed = files(ManifestPath, ManifestPath) }, "changed files"},
	} {
		f := pure(next)
		c.change(&f)
		if why := Reason(f); why == "" || !strings.Contains(why, c.word) {
			t.Errorf("%s: got %q, want it to hold %q", name, why, c.word)
		}
	}
}
