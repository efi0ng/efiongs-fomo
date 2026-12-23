package sessionusage

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/prices"
)

// message is a Claude Code assistant line. In, out and hour are its tokens: the one-hour cache writes are `hour`.
func message(id, model, at string, in, out, hour int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"cwd":"/w","message":{"id":%q,"model":%q,"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":%d,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":%d}}}}`, at, id, model, in, out, hour, hour)
}

// costState is the line a session ends with: the total by model, each as input, output, cache read, five-minute and
// one-hour cache writes.
func costState(models map[string][5]int) string {
	var parts []string
	for model, n := range models {
		parts = append(parts, fmt.Sprintf(`%q:{"inputTokens":%d,"outputTokens":%d,"cacheReadInputTokens":%d,"cacheCreationInputTokens":%d,"cacheCreationEphemeral5mInputTokens":%d,"cacheCreationEphemeral1hInputTokens":%d,"costUSD":1}`, model, n[0], n[1], n[2], n[3]+n[4], n[3], n[4]))
	}
	return `{"type":"cost-state","sessionId":"x","modelUsage":{` + strings.Join(parts, ",") + `}}`
}

func transcript(t *testing.T, home, folder, name string, lines ...string) {
	t.Helper()
	path := filepath.Join(ClaudeRoot(home), "projects", folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// spent is what a home's sessions spent, by model: input, output, cache read, five-minute and one-hour writes. The two
// ways to read it (the sessions, and the usage and status lines' flat one) must agree.
func spent(t *testing.T, home string) map[string][prices.Kinds]int64 {
	t.Helper()
	sum := func(usages []prices.Message) map[string][prices.Kinds]int64 {
		out := map[string][prices.Kinds]int64{}
		for _, m := range usages {
			n := out[m.Model]
			for kind, v := range m.Tokens {
				n[kind] += v
			}
			out[m.Model] = n
		}
		return out
	}
	sessions, _, err := ClaudeSessions(home, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var all []prices.Message
	for _, s := range sessions {
		all = append(all, s.Usages...)
	}
	flat, ok := ClaudeUsages(home)
	if !ok || !reflect.DeepEqual(sum(flat), sum(all)) {
		t.Fatalf("status reads %v (readable %v), sessions %v", sum(flat), ok, sum(all))
	}
	return sum(all)
}

func kinds(in, out, read, five, hour int64) [prices.Kinds]int64 {
	return [prices.Kinds]int64{prices.KindInput: in, prices.KindOutput: out, prices.KindCacheRead: read, prices.KindCacheWrite5m: five, prices.KindCacheWrite1h: hour}
}

const opus, sonnet = "claude-opus-5-5", "claude-sonnet-5-5"

// Claim 4: a session adds what its total holds beyond the messages before it (a subagent's included), for each model and
// kind, never below zero.
func TestAClaudeSessionAddsOnlyWhatItsTotalHoldsBeyondItsMessages(t *testing.T) {
	// the messages: 600 in, 250 out, 10 one-hour writes of opus
	messages := []string{message("m1", opus, "2026-12-11T09:00:00Z", 100, 50, 10), message("m2", opus, "2026-12-11T09:05:00Z", 200, 100, 0)}
	subagent := message("s1", opus, "2026-12-11T09:02:00Z", 300, 100, 0)
	for name, c := range map[string]struct {
		last string
		want map[string][prices.Kinds]int64
	}{
		"the total is above": {
			costState(map[string][5]int{opus: {1000, 400, 7, 30, 30}, sonnet: {5, 2, 0, 0, 0}}),
			map[string][prices.Kinds]int64{opus: kinds(1000, 400, 7, 30, 30), sonnet: kinds(5, 2, 0, 0, 0)},
		},
		"the total is below": {
			costState(map[string][5]int{opus: {50, 400, 0, 0, 0}}),
			map[string][prices.Kinds]int64{opus: kinds(600, 400, 0, 0, 10)},
		},
		"no total":           {"", map[string][prices.Kinds]int64{opus: kinds(600, 250, 0, 0, 10)}},
		"a total unreadable": {`{"type":"cost-state","modelUsage":{"` + opus + `":{"inputTokens":"many"}}}`, map[string][prices.Kinds]int64{opus: kinds(600, 250, 0, 0, 10)}},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			lines := append([]string{}, messages...)
			if c.last != "" {
				lines = append(lines, c.last)
			}
			transcript(t, home, "p", "s1.jsonl", lines...)
			transcript(t, home, "p", "s1/subagents/agent-a.jsonl", subagent)
			if got := spent(t, home); !reflect.DeepEqual(got, c.want) {
				t.Errorf("spent %v, want %v", got, c.want)
			}
			if name != "the total is above" {
				return
			}
			sessions, _, _ := ClaudeSessions(home, 0, nil)
			usages := sessions[0].Usages // the three messages, then the excess of each model
			want, _ := time.Parse(time.RFC3339, "2026-12-11T09:05:00Z")
			for _, extra := range usages[3:] {
				if extra.At == nil || *extra.At != float64(want.Unix()) {
					t.Errorf("the excess of %s counts at %v, want the last message before the line", extra.Model, extra.At)
				}
			}
		})
	}
}

// Claim 4: a copy of a session holds messages its original counts; two copies that share messages count them once, and
// a copy that holds the original's total line adds nothing for it.
func TestACopyAddsNothingForATotalThatCarriesItsOriginals(t *testing.T) {
	home := t.TempDir()
	shared := []string{message("m1", opus, "2026-12-11T09:00:00Z", 100, 50, 0), message("m2", opus, "2026-12-11T09:05:00Z", 200, 100, 0)}
	original := costState(map[string][5]int{opus: {400, 200, 0, 0, 0}}) // 100 in beyond m1 and m2
	transcript(t, home, "p", "a-original.jsonl", append(append([]string{}, shared...), original)...)
	transcript(t, home, "q", "b-copy.jsonl", append(append([]string{}, shared...), original, message("m3", opus, "2026-12-11T10:00:00Z", 10, 5, 0))...)
	if got, want := spent(t, home), map[string][prices.Kinds]int64{opus: kinds(410, 205, 0, 0, 0)}; !reflect.DeepEqual(got, want) {
		t.Errorf("spent %v, want %v: the messages once, the original's total once", got, want)
	}
}

// Claim 4: one session id in two project folders (a copy) is one session in every reading: its messages and the excess
// of its total count once.
func TestACopyWithTheSameSessionIDInTwoFoldersCountsOnce(t *testing.T) {
	home := t.TempDir()
	lines := []string{message("m1", opus, "2026-12-11T09:00:00Z", 100, 0, 0), costState(map[string][5]int{opus: {150, 0, 0, 0, 0}})}
	transcript(t, home, "a", "same.jsonl", lines...)
	transcript(t, home, "b", "same.jsonl", lines...)
	if got, want := spent(t, home), map[string][prices.Kinds]int64{opus: kinds(150, 0, 0, 0, 0)}; !reflect.DeepEqual(got, want) {
		t.Errorf("spent %v, want %v", got, want)
	}
}

// Claim 4: what a resumed run's subagent wrote after the total's line is not part of that total, so it does not shrink
// the total's excess.
func TestAResumedRunsSubagentDoesNotReduceTheExcessOfAnEarlierTotal(t *testing.T) {
	home := t.TempDir()
	transcript(t, home, "p", "s.jsonl", message("m1", opus, "2026-12-11T09:00:00Z", 100, 0, 0), costState(map[string][5]int{opus: {150, 0, 0, 0, 0}}),
		message("m2", opus, "2026-12-11T10:00:00Z", 10, 0, 0))
	transcript(t, home, "p", "s/subagents/a.jsonl", message("s1", opus, "2026-12-11T10:05:00Z", 80, 0, 0))
	if got, want := spent(t, home), map[string][prices.Kinds]int64{opus: kinds(240, 0, 0, 0, 0)}; !reflect.DeepEqual(got, want) {
		t.Errorf("spent %v, want %v: 150 of the first run, 90 after the resume", got, want)
	}
}

// What a total holds beyond the messages adds up several calls: it has the short rates, however many prompt tokens it holds.
func TestAClaudeTotalsExcessHasTheShortRates(t *testing.T) {
	home := t.TempDir()
	const haiku = "claude-haiku-5-5"
	transcript(t, home, "p", "s1.jsonl", message("m1", haiku, "2026-12-11T09:00:00Z", 1000, 0, 0), costState(map[string][5]int{haiku: {201000, 0, 0, 0, 0}}))
	sessions, _, err := ClaudeSessions(home, 0, nil)
	if err != nil || len(sessions) != 1 || len(sessions[0].Usages) != 2 {
		t.Fatalf("sessions %+v, %v", sessions, err)
	}
	list, err := prices.Parse(prices.Builtin)
	if err != nil {
		t.Fatal(err)
	}
	extra := sessions[0].Usages[1]
	if usd, priced := list.CostOf(extra); extra.Tokens[prices.KindInput] != 200000 || !priced || math.Abs(usd-200000*0.1/1e6) > 1e-12 {
		t.Errorf("the excess %+v costs %v, %v, want %v", extra, usd, priced, 200000*0.1/1e6)
	}
}
