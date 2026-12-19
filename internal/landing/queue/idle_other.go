//go:build !linux

package queue

// IdleName has no effect off Linux: only there does a process name show in the pod's process list.
func IdleName() func(idle bool) { return func(bool) {} }
