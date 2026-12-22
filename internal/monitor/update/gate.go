package update

// Gate decides whether an update may start by itself: the owner's switch is on and nothing else is running.
type Gate struct {
	On   func() bool   // "Install updates automatically"
	Busy func() string // why something is running (a command, a merge run), "" when nothing is; a reading that cannot tell is busy
}

// Allowed says whether an update may start now.
func (g Gate) Allowed() bool { return g.On != nil && g.On() && g.Busy != nil && g.Busy() == "" }

// Run runs job only when an update is allowed, and says whether it ran. A job that does not run is not queued: the next look asks again.
func (g Gate) Run(job func()) bool {
	if !g.Allowed() {
		return false
	}
	job()
	return true
}
