// Command toolstats summarises Phoenix's agent activity log: per tool, how many calls, how many
// failed and how long they took. It reads only the labels, outcomes and durations Phoenix saves.
//
//	go run ./cmd/toolstats [path-to-agent-activity.json]
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type entry struct {
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	Status  string `json:"status"`
	Ms      int64  `json:"ms"`
}

type row struct {
	Name                   string
	Calls, Failed, Unknown int
	Durations              []int64
}

func summarize(entries []entry) []row {
	byName := map[string]*row{}
	for _, e := range entries {
		if e.Kind != "tool" {
			continue
		}
		r := byName[e.Summary]
		if r == nil {
			r = &row{Name: e.Summary}
			byName[e.Summary] = r
		}
		r.Calls++
		switch e.Status {
		case "failed":
			r.Failed++
		case "completed":
			r.Durations = append(r.Durations, e.Ms)
		default:
			r.Unknown++ // logged before outcomes were recorded, or never returned
		}
	}
	rows := make([]row, 0, len(byName))
	for _, r := range byName {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Calls != rows[j].Calls {
			return rows[i].Calls > rows[j].Calls
		}
		return rows[i].Name < rows[j].Name
	})
	return rows
}

func median(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func main() {
	path := filepath.Join(os.Getenv("APPDATA"), "Phoenix", "agent-activity.json")
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var entries []entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		fmt.Fprintln(os.Stderr, "unreadable activity file:", err)
		os.Exit(1)
	}
	fmt.Printf("%-40s %6s %7s %7s %9s %8s\n", "tool", "calls", "failed", "fail %", "median ms", "no result")
	for _, r := range summarize(entries) {
		known := r.Calls - r.Unknown
		pct := "-"
		if known > 0 {
			pct = fmt.Sprintf("%.0f%%", 100*float64(r.Failed)/float64(known))
		}
		fmt.Printf("%-40s %6d %7d %7s %9d %8d\n", strings.TrimSpace(r.Name), r.Calls, r.Failed, pct, median(r.Durations), r.Unknown)
	}
}
