package newaccount_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/newaccount"
)

const hostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeFakeFakeFakeFakeFakeFakeFakeFakeFakeFake"

// loads is whether the entry text is a machine file entry the real loader takes, returned as the target it names.
func loads(t *testing.T, entry string) config.Target {
	t.Helper()
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	project := write("project.toml", "work_user = \"agent\"\nwait_minutes = 10\nidle_minutes = 30\nrepos = [\"/home/agent/p\"]\nsetup_seconds = 600\nupdate_seconds = 300\n[commands]\nsetup = \"true\"\n")
	machine := write("machine.toml", "ssh_key_file = 'k'\npool_ssh_key_file = 'p'\nknown_hosts_file = 'h'\n[pool]\nurl = 'nats://x:4222'\ncredentials_file = 'a'\nmonitor_credentials_file = 'b'\n"+entry)
	c, err := config.Load(config.Source{Project: project, Machine: machine})
	if err != nil {
		t.Fatalf("the entry does not load: %v\n%s", err, entry)
	}
	tg, err := c.Target("worker")
	if err != nil {
		t.Fatal(err)
	}
	return tg
}

// Claim 2: the printed entry loads as a machine file entry, with the host key, a Windows path with backslashes and an address as given.
func TestThePrintedEntryLoadsAsAMachineFileEntry(t *testing.T) {
	entry := newaccount.Entry("worker", `C:\fomo`, "PC-1", 2222, `C:\Users\me\AppData\Local\efiongs-fomo\accounts\worker\ssh_key`, hostKey)
	tg := loads(t, entry)
	if tg.HostKey != hostKey || !tg.Windows() || tg.Folder != `C:\fomo` || tg.Port != 2222 || tg.Address != "PC-1" || !strings.HasSuffix(tg.KeyFile, `worker\ssh_key`) {
		t.Errorf("the target read back: %+v", tg)
	}
	if strings.Contains(entry, "password") {
		t.Error("the entry names a password")
	}
}

// Another system gets the README's pointer and no change; a user or folder the machine file would refuse stops before anything runs.
func TestAnotherSystemChangesNothingAndBadNamesAreRefused(t *testing.T) {
	var out bytes.Buffer
	err := newaccount.Run(context.Background(), newaccount.Request{User: "worker", Folder: `C:\fomo`, GOOS: "linux", Pwsh: "/nonexistent/pwsh", Out: &out})
	if err != nil || !strings.Contains(out.String(), "nothing was changed") || !strings.Contains(out.String(), "A Linux account") {
		t.Errorf("another system: %v, %q", err, out.String())
	}
	for _, r := range []newaccount.Request{
		{User: "bad name", Folder: `C:\fomo`}, {User: "worker", Folder: `/fomo`}, {User: "worker", Folder: `C:\fomo\`}, {User: "a-user-name-over-twenty-chars", Folder: `C:\fomo`},
	} {
		r.GOOS, r.Out = "windows", &out
		if err := newaccount.Run(context.Background(), r); err == nil {
			t.Errorf("%+v was taken", r)
		}
	}
}

// Claim 1, the arguments and the entry on any system: a fake pwsh stands for the script, shows what it was given, answers with the
// entry facts, and the run prints the entry without those lines.
func TestRunPassesTheArgumentsAndPrintsTheEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake pwsh is a shell script")
	}
	fake := filepath.Join(t.TempDir(), "pwsh")
	body := "#!/bin/sh\nprintf '%s\\n' \"args: $*\"\nprintf 'FOMO-ENTRY\\taddress\\tPC-1\\nFOMO-ENTRY\\tport\\t22\\nFOMO-ENTRY\\tkey_file\\tC:\\\\k\\\\ssh_key\\nFOMO-ENTRY\\thost_key\\t" + hostKey + "\\n'\n"
	if err := os.WriteFile(fake, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := newaccount.Run(context.Background(), newaccount.Request{User: "worker", Folder: `C:\fomo`, DryRun: true, GOOS: "windows", Pwsh: fake, Out: &out}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"-UserName worker", `-WorkRoot C:\fomo`, "-DryRun", "[[targets]]", "host_key = '" + hostKey + "'"} {
		if !strings.Contains(got, want) {
			t.Errorf("the output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "FOMO-ENTRY") {
		t.Errorf("the facts' own lines were shown:\n%s", got)
	}
	loads(t, got[strings.Index(got, "[[targets]]\nname"):])
}

// Claim 1, on a real Windows machine: the dry run names every part and changes nothing, though the runner's user is an administrator.
func TestTheDryRunNamesEveryPartAndChangesNothing(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the script is Windows'")
	}
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("no PowerShell 7")
	}
	local, work := t.TempDir(), filepath.Join(t.TempDir(), "work")
	t.Setenv("LOCALAPPDATA", local)
	user := fmt.Sprintf("dry%d", os.Getpid())
	var out bytes.Buffer
	if err := newaccount.Run(context.Background(), newaccount.Request{User: user, Folder: work, DryRun: true, ExcludeDefender: true, Out: &out}); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, part := range []string{"1. OpenSSH server", "2. ssh key", "3. Account", "would: create standard user", "would: hide it from the sign-in screen", "4. authorized_keys", "5. Work folder", "would: make ", "would: exclude ", "6. Checks", "would: log in by ssh"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("the dry run lacks %q:\n%s", part, out.String())
		}
	}
	if err := exec.Command("net", "user", user).Run(); err == nil {
		t.Errorf("the user %s exists after a dry run", user)
	}
	for _, p := range []string{work, filepath.Join(local, "efiongs-fomo")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s exists after a dry run", p)
		}
	}
}

// Claim 1, a host key the user may not read (an ordinary user's case; the deny stands in for it when the runner is an administrator):
// the dry run says so in one line and ends well, and the entry is not printed.
func TestTheDryRunSkipsAHostKeyItCannotRead(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the script is Windows'")
	}
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("no PowerShell 7")
	}
	programData := t.TempDir()
	keyFile := filepath.Join(programData, "ssh", "ssh_host_ed25519_key.pub")
	if err := os.MkdirAll(filepath.Dir(keyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, []byte(hostKey+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	me := os.Getenv("USERDOMAIN") + `\` + os.Getenv("USERNAME")
	if o, err := exec.Command("icacls", keyFile, "/deny", me+":(R)").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v\n%s", err, o)
	}
	t.Cleanup(func() { exec.Command("icacls", keyFile, "/remove:d", me).Run() })
	if _, err := os.ReadFile(keyFile); err == nil {
		t.Fatal("the key file is still readable after the deny")
	}
	t.Setenv("ProgramData", programData)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var out bytes.Buffer
	err := newaccount.Run(context.Background(), newaccount.Request{User: fmt.Sprintf("dry%d", os.Getpid()), Folder: filepath.Join(t.TempDir(), "work"), DryRun: true, Out: &out})
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "skip: cannot read the ssh server's host key without admin rights") || strings.Contains(out.String(), "host_key") {
		t.Errorf("the skip line is missing or a host key was printed:\n%s", out.String())
	}
}

// An existing account in the Administrators group is refused by name before anything changes, the dry run included.
func TestAnExistingAdministratorAccountIsRefusedBeforeAnythingChanges(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the script is Windows'")
	}
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("no PowerShell 7")
	}
	members, err := exec.Command("net", "localgroup", "Administrators").Output()
	user := os.Getenv("USERNAME")
	if err != nil || user == "" || !strings.Contains("\n"+strings.ReplaceAll(string(members), "\r", "")+"\n", "\n"+user+"\n") {
		t.Skip("the runner's user is not a direct member of Administrators")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var out bytes.Buffer
	err = newaccount.Run(context.Background(), newaccount.Request{User: user, Folder: filepath.Join(t.TempDir(), "work"), DryRun: true, Out: &out})
	if err == nil || !strings.Contains(out.String()+err.Error(), "Administrators") || strings.Contains(out.String(), "1. OpenSSH server") {
		t.Fatalf("not refused first: %v\n%s", err, out.String())
	}
}
