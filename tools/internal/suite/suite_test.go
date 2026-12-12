package suite

import (
	"runtime/debug"
	"testing"
)

func TestTheStampedVersionWinsAndBuildInfoIsTheFallback(t *testing.T) {
	info := &debug.BuildInfo{Main: debug.Module{Version: "v0.20261128.0"}}
	for _, c := range []struct {
		stamp string
		info  *debug.BuildInfo
		ok    bool
		want  string
	}{
		{"v0.20990101.0", info, true, "v0.20990101.0"},
		{"v0.20990101.0", nil, false, "v0.20990101.0"},
		{"", info, true, "v0.20261128.0"},
		{"", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, "(devel)"},
		{"", &debug.BuildInfo{}, true, "(devel)"},
		{"", nil, false, "(devel)"},
	} {
		Version = c.stamp
		if got := Of(c.info, c.ok); got != c.want {
			t.Errorf("stamp %q, %+v: got %q, want %q", c.stamp, c.info, got, c.want)
		}
	}
	Version = ""
}
