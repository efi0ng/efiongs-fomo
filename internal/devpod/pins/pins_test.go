package pins_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
)

const good = `
[[tool]]
name = "rg"
version = "1.2.3"
program = "rg"
[tool.linux-amd64]
url = "https://example.invalid/v{version}/rg.tar.gz"
sha256 = "` + "aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11" + `"
[tool.windows-amd64]
url = "https://example.invalid/v{version}/rg.zip"
sha256 = "` + "bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22bb22" + `"
[[tool]]
name = "claude"
version = "9.9.9"
npm = "claude-pkg"
`

// A pin file's tool is an archive taken from, a runtime or an npm package at its exact version; a download needs its url and the
// publisher's 64-digit sha256 for both systems; anything else is refused when the file is read, not when a tool is installed.
func TestAPinFileIsReadWithItsVersionInTheUrlAndRefusesAnUncheckedDownload(t *testing.T) {
	tools, err := pins.Parse(good)
	if err != nil || len(tools) != 2 {
		t.Fatalf("%v, %v", tools, err)
	}
	if d, ok := tools[0].Download(pins.WindowsAMD64); !ok || d.URL != "https://example.invalid/v1.2.3/rg.zip" {
		t.Errorf("the download: %+v %v", d, ok)
	}
	if _, ok := tools[1].Download(pins.LinuxAMD64); ok {
		t.Error("an npm package has no download")
	}
	for name, bad := range map[string]string{
		"no sum":      strings.Replace(good, `sha256 = "`+"aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11aa11", `sha256 = "`+"aa11", 1),
		"no windows":  strings.Replace(good, "[tool.windows-amd64]", "[tool.windows-arm64]", 1),
		"two kinds":   strings.Replace(good, `program = "rg"`, `program = "rg"`+"\nnpm = \"x\"", 1),
		"twice":       good + good[strings.Index(good, "[[tool]]"):strings.Index(good, "[[tool]]\nname = \"claude\"")],
		"unknown key": strings.Replace(good, `version = "9.9.9"`, `version = "9.9.9"`+"\nsha = \"x\"", 1),
	} {
		if _, err := pins.Parse(bad); err == nil {
			t.Errorf("%s: a bad pin file was read", name)
		}
	}
}

// The Go the image installs is the one go.mod asks for, and the image's own tools reach no account's set-up.
func TestGosPinIsGoModsAndNoAccountInstallsTheImagesOwnTools(t *testing.T) {
	mod, err := os.ReadFile("../../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^go (\S+)`).FindStringSubmatch(string(mod))
	image, err := pins.Image()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(image, func(t pins.Tool) bool { return t.Name == "go" })
	if line == nil || i < 0 || image[i].Version != line[1] {
		t.Errorf("Go's pin is not go.mod's go line %v", line)
	}
	account, err := pins.All()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range account {
		names = append(names, tool.Name)
	}
	if got := strings.Join(names, " "); got != "node claude opencode rg fd jq gitleaks" {
		t.Errorf("an account's set-up installs %q", got)
	}
}
