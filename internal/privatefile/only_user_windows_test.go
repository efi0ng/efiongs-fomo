package privatefile

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// onlyUser fails the test unless the file's access list has one entry, the user's, and inherits none.
func onlyUser(t *testing.T, path string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("%s: the access list still inherits (control %#x, %v)", path, control, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("%s: no access list: %v", path, err)
	}
	if dacl.AceCount != 1 {
		t.Fatalf("%s: %d access entries, want 1", path, dacl.AceCount)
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
		t.Errorf("%s: the one entry is for %s, not the user %s", path, got, user.User.Sid)
	}
}
