package target

// RunningNamed is runningNamed for the tests: a program name other than the harnesses'.
var RunningNamed = runningNamed

// WindowsListing is the Windows listing script for the names, for a test that runs it with a failing Get-Process.
func WindowsListing(r Remote, names []string) string { return windowsListing(layout{r: r}, names) }
