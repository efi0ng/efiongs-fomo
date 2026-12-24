package launch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/logins"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/model"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

// bare is a Monitor with no settings file: it still opens, says why, and keeps its switches.
func bare(t *testing.T) *monitor {
	t.Helper()
	m := newMonitor(Config{SettingsPath: filepath.Join(t.TempDir(), "none.toml"), Env: settings.Env{}, Version: "v0.0.0"}, t.TempDir())
	return m
}

func TestSwitchesReadBackAndAMissingOrDamagedFileReadsUpdatesOnAndThePaidKeyOff(t *testing.T) {
	dir := t.TempDir()
	if got := LoadSwitches(dir); !got.InstallUpdates || got.UsePaidKey {
		t.Errorf("no file: %+v", got)
	}
	if err := SaveSwitches(dir, model.Switches{InstallUpdates: false, UsePaidKey: true}); err != nil {
		t.Fatal(err)
	}
	if got := LoadSwitches(dir); got.InstallUpdates || !got.UsePaidKey {
		t.Errorf("a saved choice reads back as %+v", got)
	}
	for _, damaged := range []string{"{not json", "", `{"usePaidKey": "yes"}`, `{"installUpdates": 3, "usePaidKey": true}`, "{}", "[]", "null"} {
		if err := os.WriteFile(switchesPath(dir), []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadSwitches(dir); !got.InstallUpdates || got.UsePaidKey {
			t.Errorf("%q reads as %+v, want updates on and the paid key off", damaged, got)
		}
	}
	if err := SaveSwitches(dir, model.DefaultSwitches()); err != nil {
		t.Fatal(err)
	}
	if written, _ := os.ReadFile(switchesPath(dir)); string(written) != `{"installUpdates":true,"usePaidKey":false}` {
		t.Errorf("the file is %q", written)
	}
}

func TestOneSwitchSavedKeepsTheOtherAndAFailedSaveKeepsTheOldChoiceAndSaysWhy(t *testing.T) {
	m := bare(t)
	if got := m.commit(func(s *model.Switches) { s.UsePaidKey = true }); !got.Settings.UsePaidKey || !got.Settings.InstallUpdates {
		t.Errorf("the paid key on: %+v", got.Settings)
	}
	if got := m.commit(func(s *model.Switches) { s.InstallUpdates = false }); got.Settings.InstallUpdates || !got.Settings.UsePaidKey {
		t.Errorf("updates off lost the paid key: %+v", got.Settings)
	}
	if file := LoadSwitches(m.dir); file.InstallUpdates || !file.UsePaidKey {
		t.Errorf("the file holds %+v", file)
	}
	// A folder where the file belongs cannot be written over: the switch stays as it was and the page says why.
	_ = os.Remove(switchesPath(m.dir))
	if err := os.MkdirAll(filepath.Join(switchesPath(m.dir), "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := m.commit(func(s *model.Switches) { s.InstallUpdates = true }); got.Settings.InstallUpdates || !strings.Contains(got.Error, "not saved") {
		t.Errorf("a failed save showed %+v with error %q", got.Settings, got.Error)
	}
}

func TestAMissingSettingsFileOpensTheMonitorWithItsReasonAndNoReadings(t *testing.T) {
	m := bare(t)
	page := m.app.Model()
	if !strings.Contains(page.Error, "none.toml") || len(m.w.sources) != 0 || m.logins != nil {
		t.Errorf("error %q, %d readings, logins %v", page.Error, len(m.w.sources), m.logins)
	}
	if line, _ := os.ReadFile(filepath.Join(m.dir, "logs", "monitor.log")); !strings.Contains(string(line), "none.toml") {
		t.Errorf("the log says %q", line)
	}
}

// A Claude sign-in that saves its token, with ChatGPT signed in and nothing else to warn of, pushes a model whose warnings are an empty list:
// the page draws m.warnings, and null stopped it part way, leaving "Waiting for your browser" on screen and a new window blank.
func TestASignInThatEndsWithNothingToWarnOfPushesAnEmptyWarningListNotNull(t *testing.T) {
	at := time.Date(2026, 12, 11, 20, 30, 0, 0, time.UTC)
	m := bare(t)
	m.app.Clock, m.app.Origin = func() time.Time { return at }, at
	m.logins = logins.New(t.TempDir(), nil)
	m.logins.Now = func() time.Time { return at }
	m.app.Logins = m.logins.Readings
	chatgpt := fmt.Sprintf(`{"refresh_token": "made-up", "refresh_expires_at": %d}`, at.Add(20*24*time.Hour).Unix())
	if err := os.WriteFile(filepath.Join(m.logins.Dir, "chatgpt.json"), []byte(chatgpt), 0o600); err != nil {
		t.Fatal(err)
	}
	m.logins.RunClaude = func(context.Context) ([]byte, error) {
		return []byte("Your token: sk-ant-oat01-made-up-for-the-test-only\r\n"), nil
	}
	pushed := make(chan []byte, 4)
	m.logins.Changed = func() { // what the window's push does: the whole model, as JSON
		data, err := json.Marshal(m.app.Model())
		if err != nil {
			t.Error(err)
		}
		pushed <- data
	}
	if got := m.press("signin:claude"); got != "" {
		t.Fatalf("the press was refused: %q", got)
	}
	var raw []byte
	for range 2 { // the start of the sign-in, then its end
		select {
		case raw = <-pushed:
		case <-time.After(10 * time.Second):
			t.Fatal("the sign-in pushed no model at its end")
		}
	}
	if !bytes.Contains(raw, []byte(`"warnings":[]`)) {
		t.Errorf("after the sign-in the model's warnings are %s, want []", warningsOf(raw))
	}
}

func warningsOf(model []byte) string {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(model, &m)
	return string(m["warnings"])
}

func TestAPressOfAnythingButASignInIsRefusedInWordsAndASignInNotOfferedIsNotRun(t *testing.T) {
	m := bare(t)
	if got := m.press("stop:droplet"); got == "" {
		t.Error("a button that is not connected ran")
	}
	if got := m.press("signin:claude"); !strings.Contains(got, "not offered") {
		t.Errorf("a sign-in with no login folder: %q", got)
	}
}

// A press runs only what the latest readings offer: with no readings nothing is offered, so no command starts and the refusal is in words.
func TestAPressOfAButtonThatIsNotOfferedRunsNothingAndSaysWhy(t *testing.T) {
	m := bare(t)
	spawned := 0
	m.controls.Spawn = func(string, []string, string, string, []string) error { spawned++; return nil }
	for _, id := range []string{"stop:droplet", "start:droplet", "drop:sample-dev-1", "remove:runpod:p1", "install:tools-v1.0.0", ""} {
		if got := m.press(id); got == "" || spawned != 0 {
			t.Errorf("%q gave %q and spawned %d", id, got, spawned)
		}
	}
	if logs, _ := filepath.Glob(filepath.Join(commandLogs(m.dir), "[0-9]*.log")); len(logs) != 0 {
		t.Errorf("a refused press left a log: %v", logs)
	}
}
