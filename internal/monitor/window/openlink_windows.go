//go:build windows

package window

import "golang.org/x/sys/windows"

// OpenBrowser opens an address in the owner's default browser; the window calls it only for an address its own model gave.
func OpenBrowser(url string) error {
	address, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, address, nil, nil, windows.SW_SHOWNORMAL)
}
