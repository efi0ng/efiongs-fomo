package callerkey_test

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/callerkey"
)

// On Windows a made key has one access entry, the user's, and inherits none: nobody else can read it.
func TestAKeyMadeOnWindowsIsReadableByItsUserOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dev-pod")
	if _, err := callerkey.Ensure(path); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("the access list still inherits (control %#x, %v)", control, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("no access list: %v", err)
	}
	if dacl.AceCount != 1 {
		t.Fatalf("%d access entries, want 1", dacl.AceCount)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if got := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); !got.Equals(user.User.Sid) {
		t.Errorf("the one entry is for %s, not the user %s", got, user.User.Sid)
	}
}
