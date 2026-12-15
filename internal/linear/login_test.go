package linear

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoginOrder(t *testing.T) {
	// Each case lists files by name; the environment lines and the .env text vary.
	cases := []struct {
		name   string
		env    []string
		dotenv string
		files  map[string]string
		want   string
	}{
		{"environment first", []string{"LINEAR_API_KEY=env", "SECRETS_FILES=%D%/s1"}, "LINEAR_API_KEY=dot",
			map[string]string{"s1": "LINEAR_API_KEY=s1"}, "env"},
		{"later secrets file wins", []string{"SECRETS_FILES=%D%/s1;%D%/s2"}, "",
			map[string]string{"s1": "LINEAR_API_KEY=s1", "s2": "LINEAR_API_KEY=s2"}, "s2"},
		{"a later empty value falls through", []string{"SECRETS_FILES=%D%/s1;%D%/s2"}, "",
			map[string]string{"s1": "LINEAR_API_KEY=s1", "s2": "LINEAR_API_KEY="}, "s1"},
		{"secrets before settings", []string{"SECRETS_FILES=%D%/s1", "SETTINGS_FILE=%D%/set"}, "",
			map[string]string{"s1": "LINEAR_API_KEY=s1", "set": "LINEAR_API_KEY=set"}, "s1"},
		{"settings before .env", []string{"SETTINGS_FILE=%D%/set"}, "LINEAR_API_KEY=dot",
			map[string]string{"set": "LINEAR_API_KEY=set"}, "set"},
		{"the pointers come from .env when the environment lacks them", nil, "SECRETS_FILES=%D%/s1\nSETTINGS_FILE=%D%/set",
			map[string]string{"s1": "OTHER=1", "set": "LINEAR_API_KEY=set"}, "set"},
		{"a set but empty pointer names no files", []string{"SECRETS_FILES="}, "SECRETS_FILES=%D%/s1\nLINEAR_API_KEY=dot",
			map[string]string{"s1": "LINEAR_API_KEY=s1"}, "dot"},
		{".env last", nil, "LINEAR_API_KEY=dot", nil, "dot"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := isolate(t)
			for name, text := range c.files {
				writeFile(t, filepath.Join(dir, name), text)
			}
			writeFile(t, filepath.Join(dir, ".env"), strings.ReplaceAll(c.dotenv, "%D%", dir))
			pairs := []string{"D=" + dir}
			for _, p := range c.env {
				pairs = append(pairs, strings.ReplaceAll(p, "%D%", dir))
			}
			login, err := NewEnv(pairs, dir, dir).FindLogin()
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := login.Header(false); got != c.want {
				t.Errorf("key %q, want %q", got, c.want)
			}
		})
	}
}

func TestAppLoginBeatsKeyAndNoLoginIsRefused(t *testing.T) {
	dir := isolate(t)
	login, err := NewEnv([]string{"LINEAR_API_KEY=k", "LINEAR_CLIENT_ID=id", "LINEAR_CLIENT_SECRET=s"}, dir, dir).FindLogin()
	if _, ok := login.(*AppLogin); err != nil || !ok {
		t.Errorf("login %T, err %v: want the app login", login, err)
	}
	_, err = NewEnv(nil, dir, dir).FindLogin()
	want := "LINEAR_API_KEY is not set (environment, the files SECRETS_FILES names, the file SETTINGS_FILE names, or .env in the current directory)"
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
