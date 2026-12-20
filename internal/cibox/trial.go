package cibox

import (
	"fmt"
	"regexp"
	"strings"
)

// Refusal is why name is not a trial box's name, "" when it is: the trial prefix and up to MaxSuffix lower-case letters or digits, so it can never
// be the live box's.
func (t Trial) Refusal(name string) string {
	if t.suffix(name) != "" {
		return ""
	}
	return fmt.Sprintf("'%s' is not a trial name: use %s and up to %d letters or digits", name, t.NamePrefix, t.MaxSuffix)
}

func (t Trial) suffix(name string) string {
	rest, ok := strings.CutPrefix(name, t.NamePrefix)
	if !ok || !regexp.MustCompile(fmt.Sprintf(`^[a-z0-9]{1,%d}$`, t.MaxSuffix)).MatchString(rest) {
		return ""
	}
	return rest
}

// PodPrefixOf, DevPrefixOf and LandingPrefixOf are the name prefixes of trial box name's own pods, dev pods and landing pods: a sweep by one box's
// settings can only reach that box's. name must pass Refusal.
func (t Trial) PodPrefixOf(name string) string { return t.PodPrefix + t.suffix(name) + "-" }
func (t Trial) DevPrefixOf(name string) string { return t.DevPrefix + t.suffix(name) + "-" }
func (t Trial) LandingPrefixOf(name string) string {
	return t.LandingPrefix + t.suffix(name) + "-"
}
