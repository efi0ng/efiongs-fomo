package progresslog

import "testing"

// Claim 5: the session and harness are the harness's own variables, in order, else the first ancestor that is not a shell, the
// launcher or this tool (the same for every append of one session, whichever shell runs it), else "unknown". The tables model
// Windows (fomo.exe above progress.exe, a new shell for each command) and Linux (the launcher replaced itself).
func TestTheSessionIsTheHarnessesOwnElseTheFirstAncestorThatIsNoShell(t *testing.T) {
	table := func(rows map[int]Proc) ProcTable {
		return func(pid int) (Proc, bool) { row, ok := rows[pid]; return row, ok }
	}
	harness := Proc{Parent: 1, Name: "node.exe", Start: "T1"}
	windows := table(map[int]Proc{
		10: {Parent: 9, Name: "progress.exe", Start: "a"}, 9: {Parent: 8, Name: "fomo.exe", Start: "b"}, 8: {Parent: 7, Name: "pwsh.exe", Start: "c"}, 7: harness,
		20: {Parent: 19, Name: "progress.exe", Start: "d"}, 19: {Parent: 18, Name: "fomo.exe", Start: "e"}, 18: {Parent: 7, Name: "cmd.exe", Start: "f"},
	})
	linux := table(map[int]Proc{30: {Parent: 29, Name: "progress"}, 29: {Parent: 7, Name: "bash"}, 7: harness})
	reused := table(map[int]Proc{30: {Parent: 29, Name: "progress"}, 29: {Parent: 7, Name: "bash"}, 7: {Parent: 1, Name: "node.exe", Start: "T2"}})
	idOf := func(tab ProcTable, pid int) string { id, h := Identify(env(), tab, pid); _ = h; return id }
	first, second := idOf(windows, 10), idOf(windows, 20)
	if first != second || len(first) != len("proc-")+12 || idOf(linux, 30) != first {
		t.Errorf("one session got %q, %q and %q", first, second, idOf(linux, 30))
	}
	if idOf(reused, 30) == first {
		t.Error("a new process that got the old id has the old session")
	}
	for name, tab := range map[string]ProcTable{"no table": nil, "only shells above": table(map[int]Proc{5: {Parent: 4, Name: "progress"}, 4: {Parent: 0, Name: "bash"}}), "a gone process": table(nil)} {
		if id, h := Identify(env(), tab, 5); id != Unknown || h != Unknown {
			t.Errorf("%s: %q %q", name, id, h)
		}
	}
	for variable, want := range map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-code", "PI_SESSION_ID": "pi", "OPENCODE_SESSION_ID": "opencode"} {
		if id, h := Identify(env(variable, "sess-9"), windows, 10); id != "sess-9" || h != want {
			t.Errorf("%s: %q %q", variable, id, h)
		}
	}
	if id, h := Identify(env("PI_SESSION_ID", "p", "CLAUDE_CODE_SESSION_ID", "c"), nil, 1); id != "c" || h != "claude-code" {
		t.Errorf("order: %q %q", id, h)
	}
}
