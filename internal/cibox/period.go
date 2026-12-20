package cibox

import (
	"fmt"
	"strings"
)

// DefaultDays is a schedule's period when its setting is not a whole number of days.
const DefaultDays = 1

// Period is a setting's period in whole days (0 is off), as the daemon reads it. A value that is not a whole number from 0 is the default, with a line saying so.
func Period(settings map[string]string, key string) (days int, note string) {
	value, ok := settings[key]
	if !ok { // the box's file holds only what was set
		return DefaultDays, ""
	}
	value = strings.TrimSpace(value)
	if n, ok := wholeDays(value); ok {
		return n, ""
	}
	return DefaultDays, fmt.Sprintf("%s='%s' is not a whole number of days; using %d.", key, value, DefaultDays)
}

// wholeDays is a number from ASCII digits only.
func wholeDays(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' || n > 1<<20 {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}
