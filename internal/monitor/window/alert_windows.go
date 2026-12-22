//go:build windows

package window

import "golang.org/x/sys/windows"

// Alert shows an error in a message box, where no window is there to show it in.
func Alert(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	_, _ = windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONERROR)
}
