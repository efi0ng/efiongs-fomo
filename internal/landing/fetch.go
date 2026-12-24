package landing

import (
	"context"
	"strings"
	"time"
)

// refLockRetries and refLockWait are how long a fetch that finds the ref locked waits for the fetch holding it.
const (
	refLockRetries = 3
	refLockWait    = 150 * time.Millisecond
)

// RefreshTarget refreshes origin's tracking ref of a target branch in dir. It says whether the ref may be read as fresh and,
// when it may not, why. A fetch that fails only because another fetch of the same ref holds its lock (the daemon's own
// update and a job's read of the spend ceiling meet there) is tried again briefly and then reads as fresh, since the
// other fetch has written the ref; any other failure (origin cannot be reached) leaves the ref as old as it was, which no
// decision may rest on.
func RefreshTarget(ctx context.Context, git func(ctx context.Context, dir string, args ...string) (int, string), dir, target string) (fresh bool, text string) {
	for try := 0; ; try++ {
		code, out := git(ctx, dir, "fetch", "-q", "--no-tags", "origin", "+refs/heads/"+target+":refs/remotes/origin/"+target)
		if code == 0 {
			return true, ""
		}
		if !refLocked(out) {
			return false, out
		}
		if try == refLockRetries {
			return true, out
		}
		select {
		case <-ctx.Done():
			return false, out
		case <-time.After(refLockWait):
		}
	}
}

// refLocked says the failure is the lock of a ref (or a file under .git) that another git process holds.
func refLocked(out string) bool {
	return strings.Contains(out, "cannot lock ref") || strings.Contains(out, ".lock': File exists")
}
