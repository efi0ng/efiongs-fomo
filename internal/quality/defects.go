package quality

import (
	"fmt"
	"sort"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/linear"
)

// NoLogin is measure 5's line when there is no Linear login.
const NoLogin = "not measured: no Linear login"

// Defects is measure 5: the issues recording a defect found after landing, per calendar month (UTC) of creation. A
// Note is the line saying why they could not be read, which stands in their place.
type Defects struct {
	Note   string
	Months []NameCount
	Total  int
}

// FetchDefects reads the team's issues with the settings' label and defect label from Linear, never writing. The login
// is the one env finds: the process environment, the files it names, and the .env of the root env was made for.
func (s *Settings) FetchDefects(env *linear.Env, until string) Defects {
	if s.DefectLabel == "" {
		return Defects{Note: "not measured: no defect_label in the settings"}
	}
	client, err := linear.ClientFromEnv(env)
	if err != nil {
		if strings.Contains(err.Error(), "is not set") {
			return Defects{Note: NoLogin}
		}
		return Defects{Note: "not measured: " + err.Error()}
	}
	labels := []string{s.DefectLabel}
	if s.LinearLabel != "" {
		labels = []string{s.LinearLabel, s.DefectLabel}
	}
	issues, err := client.List(linear.ListOptions{Team: s.LinearTeam, Labels: labels, AllPages: true, Full: true}, env)
	if err != nil {
		return Defects{Note: fmt.Sprintf("not measured: %v", err)}
	}
	return DefectsByMonth(issues, until)
}

// DefectsByMonth counts the issues (Linear nodes with createdAt) per month of creation, up to until (empty: all).
func DefectsByMonth(issues []any, until string) Defects {
	counts := map[string]int{}
	total := 0
	for _, issue := range issues {
		obj, _ := issue.(*linear.Object)
		created, _ := obj.Get("createdAt").(string)
		if len(created) < 10 || (until != "" && created[:10] > until) {
			continue
		}
		counts[created[:7]]++
		total++
	}
	d := Defects{Total: total}
	for month, n := range counts {
		d.Months = append(d.Months, NameCount{month, n})
	}
	sort.Slice(d.Months, func(i, j int) bool { return d.Months[i].Name < d.Months[j].Name })
	return d
}
