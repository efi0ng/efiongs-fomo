// Package memory is the box's memory reading: one JSON line from /proc, which the box's timer writes to the journal each minute, where the Services Monitor
// can read it over ssh, and which a central Droplet and a product box also send to the central broker (Sender). A process is its name and its user, never its
// command line: a token in an argument must not reach the journal or a computer's log. The line's keys, their order and its spacing are the ones the
// Monitor's reader was written for.
package memory

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Where says which files to read: /proc and /etc/passwd on a box.
type Where struct {
	Proc, Passwd string
	Now          int64
}

// Default is where a box keeps them.
func Default(now int64) Where { return Where{Proc: "/proc", Passwd: "/etc/passwd", Now: now} }

// top is how many processes the line names.
const top = 3

// Line is the reading, with no line end. A file that cannot be read gives zeros, and null for the figures that may be absent.
func Line(w Where) string {
	mem := meminfo(readLines(filepath.Join(w.Proc, "meminfo")))
	load := ""
	if f := strings.Fields(firstLine(filepath.Join(w.Proc, "loadavg"))); len(f) > 0 {
		load = f[0]
	}
	cpus := 0
	for _, line := range readLines(filepath.Join(w.Proc, "cpuinfo")) {
		if rest, ok := strings.CutPrefix(line, "processor"); ok && strings.HasPrefix(strings.TrimLeft(rest, " \t"), ":") {
			cpus++
		}
	}
	avg10, avg60 := pressure(readLines(filepath.Join(w.Proc, "pressure", "memory")))
	users := users(readLines(w.Passwd))
	var procs []string
	for _, p := range biggest(w.Proc) {
		who, ok := users[p.uid]
		if !ok {
			who = p.uid
		}
		procs = append(procs, fmt.Sprintf(`{"name": "%s", "user": "%s", "mb": %d}`, clean(p.name), clean(who), p.kb/1024))
	}
	return fmt.Sprintf(`{"t": %d, "mem_total_mb": %d, "mem_available_mb": %d, "swap_total_mb": %d, "swap_free_mb": %d, "load1": %s, "cpus": %d, "psi_some_avg10": %s, "psi_some_avg60": %s, "top": [%s]}`,
		w.Now, mem["MemTotal"]/1024, mem["MemAvailable"]/1024, mem["SwapTotal"]/1024, mem["SwapFree"]/1024, orNull(load), cpus, orNull(avg10), orNull(avg60), strings.Join(procs, ", "))
}

func orNull(s string) string {
	if s == "" {
		return "null"
	}
	return s
}

// clean keeps the printable ASCII of a name and escapes what a JSON string would end on.
func clean(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c < ' ' || c > '~':
		case c == '\\' || c == '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func readLines(file string) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 1<<20)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

func firstLine(file string) string {
	if lines := readLines(file); len(lines) > 0 {
		return lines[0]
	}
	return ""
}

// meminfo is the figures of /proc/meminfo in kB by name.
func meminfo(lines []string) map[string]int64 {
	out := map[string]int64{}
	for _, line := range lines {
		f := strings.FieldsFunc(line, func(r rune) bool { return r == ':' || r == ' ' })
		if len(f) >= 2 {
			out[f[0]] = number(f[1])
		}
	}
	return out
}

// number is a count's leading digits, 0 when it has none.
func number(s string) int64 {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.ParseInt(s[:end], 10, 64)
	return n
}

// pressure is the memory pressure's "some" line: its 10 and 60 second averages, as the file spells them.
func pressure(lines []string) (avg10, avg60 string) {
	some := ""
	for _, line := range lines {
		if strings.HasPrefix(line, "some ") {
			some = line
		}
	}
	for _, f := range strings.Fields(some) {
		if v, ok := strings.CutPrefix(f, "avg10="); ok {
			avg10 = v
		}
		if v, ok := strings.CutPrefix(f, "avg60="); ok {
			avg60 = v
		}
	}
	return avg10, avg60
}

// users is the login of each user id: the first line of the passwd file to name an id wins.
func users(lines []string) map[string]string {
	out := map[string]string{}
	for _, line := range lines {
		f := strings.Split(line, ":")
		id := ""
		if len(f) >= 3 {
			id = f[2]
		}
		if _, ok := out[id]; !ok {
			out[id] = f[0]
		}
	}
	return out
}

type process struct {
	kb        int64
	uid, name string
}

// biggest is the processes with the most resident memory, most first; a process with none (a kernel thread) is not one.
func biggest(proc string) []process {
	entries, _ := os.ReadDir(proc)
	var all []process
	for _, e := range entries {
		if n := e.Name(); n == "" || n[0] < '0' || n[0] > '9' {
			continue
		}
		var p process
		has := false
		for _, line := range readLines(filepath.Join(proc, e.Name(), "status")) {
			switch {
			case strings.HasPrefix(line, "Name:"):
				p.name, _, _ = strings.Cut(line[min(len("Name:\t"), len(line)):], "\t") // the kernel's own layout: "Name:", a tab, the name
			case strings.HasPrefix(line, "Uid:"):
				p.uid = firstWord(strings.TrimPrefix(line, "Uid:"))
			case strings.HasPrefix(line, "VmRSS:"):
				p.kb, has = number(firstWord(strings.TrimPrefix(line, "VmRSS:"))), true
			}
		}
		if has {
			all = append(all, p)
		}
	}
	// Most memory first; equal figures in the order of their whole line, as `sort` does with a last resort.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].kb != all[j].kb {
			return all[i].kb > all[j].kb
		}
		return fmt.Sprintf("%d\t%s\t%s", all[i].kb, all[i].uid, all[i].name) < fmt.Sprintf("%d\t%s\t%s", all[j].kb, all[j].uid, all[j].name)
	})
	return all[:min(top, len(all))]
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}
