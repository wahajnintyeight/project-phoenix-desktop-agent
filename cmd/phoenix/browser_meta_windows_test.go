package main

import (
	"os"
	"regexp"
	"testing"
)

// Every tool the bridge accepts must be handled by browserCallMeta, or it is refused before it
// runs. browser_click_text and browser_extract were once missing from its argument switch.
func TestEveryBrowserArgumentTypeHasMeta(t *testing.T) {
	src, err := os.ReadFile("browser_tools_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	meta := regexp.MustCompile(`(?s)func browserCallMeta\(.*?\r?\n}\r?\n`).Find(src)
	for _, m := range regexp.MustCompile(`case \*browser\.(\w+Args):`).FindAllStringSubmatch(string(src), -1) {
		name := m[1]
		// These are answered before the switch, by tool name.
		if name == "NoArgs" || name == "OpenTabArgs" || name == "NavigateArgs" {
			continue
		}
		if !regexp.MustCompile(`browser\.` + name + `\b`).Match(meta) {
			t.Errorf("browserCallMeta does not handle %s", name)
		}
	}
}
