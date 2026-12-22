//go:build !windows

package command

import "syscall"

// attributes is empty off Windows: no system here opens a window for a child. It is not nil, so a caller adds to it.
func attributes() *syscall.SysProcAttr { return &syscall.SysProcAttr{} }
