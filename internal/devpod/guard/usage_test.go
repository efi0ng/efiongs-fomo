package guard_test

import (
	"fmt"
	"strings"
	"testing"
)

// usageSent is the line that prints how many usage messages the fake cistore was given.
const usageSent = `echo "usage $(cat "$SENT.usage" 2>/dev/null | wc -l)"`

const usageLine = `{"v":1,"kind":"usage","models":{"m":1}}`

// usageOf is the settings of a guard with the usage command, removing at 1000 s and sending usage at most every 600 s.
func usageOf(t *testing.T, usage string) []string {
	t.Helper()
	return append(reporting(t, ""), "USAGE="+usage, "IDLE_S=1000", "USAGE_EVERY=600")
}

// Decision 9 and claim 4: usage goes at the first step, not again while it is unchanged, again after a change once 10
// minutes have passed, and once when the guard starts removing; it never replaces the report (the fake cistore keeps them
// apart by kind). A project with no usage line sends none.
func TestUsageIsSentAtTheFirstStepOnChangeAfterTenMinutesAndOnceWhenRemoving(t *testing.T) {
	work := clone(t)
	steps := `echo '` + usageLine + `' >"$DIR/u"; step 0; ` + usageSent + `; step 100; step 599; ` + usageSent + `
echo '{"v":1,"kind":"usage","models":{"m":2}}' >"$DIR/u"; step 600; ` + usageSent + `; step 700; step 1000; ` + usageSent + `; step 1100; step 1200; ` + usageSent + `
echo "last $(tail -n 1 "$SENT.usage")"; echo "report $(jq -r .kind "$SENT/last.json")"`
	out := drive(t, work, steps, usageOf(t, `cat "$DIR/u"`)...)
	var got []string // the usage counts and the last message, without the reports between
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "usage ") || strings.HasPrefix(line, "last ") || strings.HasPrefix(line, "report ") {
			got = append(got, line)
		}
	}
	want := []string{"usage 1", "usage 1", "usage 2", "usage 3", "usage 3", `last {"v":1,"kind":"usage","models":{"m":2}}`, "report dev"}
	if strings.Join(got, "|") != strings.Join(want, "|") || !strings.Contains(out, "1000 cleared") || !strings.Contains(out, "700 kept") {
		t.Fatalf("%s", out)
	}
	t.Run("no usage line: none is sent", func(t *testing.T) {
		out := drive(t, work, "step 0; step 1800; "+usageSent, reporting(t, "")...)
		if !strings.HasSuffix(out, "usage 0") || !strings.Contains(out, "1800 cleared") {
			t.Fatalf("%s", out)
		}
	})
}

// Claim 2: only the first line, one JSON object of kind usage within 8 KB, is sent; nothing goes of anything else, not even
// at the removal.
func TestUsageThatIsTooLongOrNotOneUsageObjectIsNotSent(t *testing.T) {
	work := clone(t)
	big := `printf '{"v":1,"kind":"usage","pad":"%s"}\n' "$(head -c 9000 /dev/zero | tr '\0' a)"`
	for name, c := range map[string]struct {
		cmd  string
		want int
	}{
		"over 8 KB":         {big, 0},
		"not JSON":          {`echo usage`, 0},
		"two objects":       {`echo '` + usageLine + ` ` + usageLine + `'`, 0},
		"an array":          {`echo '[1]'`, 0},
		"a report's kind":   {`echo '{"v":1,"kind":"dev"}'`, 0},
		"nothing":           {`true`, 0},
		"a failing command": {`echo '` + usageLine + `'; exit 1`, 0},
		"the first line":    {`echo '` + usageLine + `'; echo more`, 2},
	} {
		t.Run(name, func(t *testing.T) {
			out := drive(t, work, "step 0; step 1800; "+usageSent, usageOf(t, c.cmd)...)
			if !strings.HasSuffix(out, fmt.Sprintf("usage %d", c.want)) || !strings.Contains(out, "1800 cleared") {
				t.Fatalf("%s", out)
			}
		})
	}
}

// Claim 1 (must catch): a usage command that hangs is killed with its child, sends nothing and delays no removal.
func TestAHungUsageCommandSendsNothingDelaysNoRemovalAndLeavesNothingBehind(t *testing.T) {
	work := clone(t)
	hang := `cat >"$DIR/hung-usage.sh" <<'END'
#!/bin/sh
sleep 300 &
echo $! >>"$DIR/children"
sleep 300
END
chmod +x "$DIR/hung-usage.sh"
`
	env := append(usageOf(t, `sh "$DIR/hung-usage.sh"`), "STATUS_S=1", "KILL_S=1")
	out := drive(t, work, hang+"step 0; step 1000; "+usageSent+"; "+aliveChildren, env...)
	if !strings.Contains(out, "1000 cleared") || strings.Contains(out, "alive") || !strings.Contains(out, "usage 0") || !strings.HasSuffix(out, "checked") {
		t.Fatalf("%s", out)
	}
}

// Claim 3: a report send that is still running (it hangs) does not stop the removing usage send.
func TestAReportSendStillRunningDoesNotStopTheRemovingUsageSend(t *testing.T) {
	work := clone(t)
	cistore := `cat >"$DIR/hung-cistore" <<'END'
#!/bin/sh
if grep -q '"kind":"usage"' "$2"; then cat "$2" >>"$SENT.usage"; exit 0; fi
sleep 300 &
echo $! >>"$DIR/children"
sleep 300
END
chmod +x "$DIR/hung-cistore"
`
	env := append(usageOf(t, `echo '`+usageLine+`'`), "CISTORE=@dir@/hung-cistore", "IDLE_S=10", "REPORT_S=3", "KILL_S=1", "REPORT_EVERY=3", "NOSETTLE=1")
	out := drive(t, work, cistore+"step 0; step 5; step 12; "+usageSent+"; sleep 5; "+aliveChildren, env...)
	if !strings.Contains(out, "12 cleared\nusage 2\n") || strings.Contains(out, "alive") {
		t.Fatalf("%s", out)
	}
}
