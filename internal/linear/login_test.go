package linear

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The order of the layers is tested once, on the shared lookup (internal/secretfile); here the client finds its key
// with nothing but the Factory's secrets folder.
func TestLoginIsFoundInTheFactorysSecretsFolderAlone(t *testing.T) {
	dir := isolate(t)
	folder, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, nil), Home: func() (string, error) { return dir, nil }}.Secrets()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(folder, "secrets.env"), "LINEAR_API_KEY=from-base\n")
	login, err := NewEnv(nil, dir, dir).FindLogin()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := login.Header(false); got != "from-base" {
		t.Errorf("key %q, want the base's", got)
	}
}

func TestAppLoginBeatsKeyAndNoLoginIsRefused(t *testing.T) {
	dir := isolate(t)
	login, err := NewEnv([]string{"LINEAR_API_KEY=k", "LINEAR_CLIENT_ID=id", "LINEAR_CLIENT_SECRET=s"}, dir, dir).FindLogin()
	if _, ok := login.(*AppLogin); err != nil || !ok {
		t.Errorf("login %T, err %v: want the app login", login, err)
	}
	_, err = NewEnv(nil, dir, dir).FindLogin()
	want := "LINEAR_API_KEY is not set (environment, the files SECRETS_FILES or SETTINGS_FILE names, .env in the current directory, or the Factory's secrets folder)"
	if err == nil || err.Error() != want {
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestMalformedLineIsRefusedWithoutItsText(t *testing.T) {
	dir := isolate(t)
	writeFile(t, filepath.Join(dir, ".env"), "LINEAR_API_KEY=fine\nthis is the secret-text\n")
	_, err := NewEnv(nil, dir, dir).FindLogin()
	if err == nil || strings.Contains(err.Error(), "secret-text") || !strings.Contains(err.Error(), "line 2: not KEY=VALUE (the line is not shown)") {
		t.Errorf("error %v", err)
	}
}
