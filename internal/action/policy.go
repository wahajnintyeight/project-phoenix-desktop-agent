package action

import (
	"regexp"
	"strings"
)

// The contextual review: before a step that sends, pays, deletes, shares, changes security or
// runs a command, the user is asked. It is decided here from what Windows says is under the
// pointer or has the keyboard, not only from what the model claims, and it errs toward asking.

// Target is what an action would act on.
type Target struct {
	ControlName string
	ControlRole string
	App         string // process name of the window
	WindowTitle string
}

var (
	riskyName = regexp.MustCompile(`(?i)\b(send|submit|publish|post|tweet|pay|buy|purchase|place order|order now|checkout|subscribe|donate|transfer|withdraw|delete|erase|format|empty recycle bin|share|invite|grant|allow access|authorize|change password|disable|turn off|uninstall|sign and|book now|confirm (order|payment|booking|purchase|delete))\b`)
	// Names that contain a risky word but only move around.
	harmlessName  = regexp.MustCompile(`(?i)\b(send feedback to microsoft|show|view|search|filter|cancel|back|close)\b`)
	commandApps   = regexp.MustCompile(`(?i)^(cmd|powershell|pwsh|windowsterminal|conhost|openconsole|wsl|bash|mintty|regedit|mmc|taskmgr)(\.exe)?$`)
	messageFields = regexp.MustCompile(`(?i)\b(message|reply|compose|comment|chat|tweet|post)\b`)
	riskyChords   = map[string]string{
		"shift+delete": "delete permanently",
		"ctrl+enter":   "send or submit",
		"win+r":        "open the Run box",
		"win+x":        "open the administrator menu",
	}
)

// Review reports whether the user must approve the action first, and why.
func Review(a Action, t Target) (bool, string) {
	if risk := strings.TrimSpace(a.Risk); risk != "" && !strings.EqualFold(risk, "none") && a.Type.Input() {
		return true, "the agent marked this step as: " + clip(risk, 120)
	}
	switch a.Type {
	case Click, DoubleClick, MouseDown:
		return reviewName(t.ControlName, t.ControlRole)
	case KeyPress, Shortcut, KeyDown:
		c, err := ParseChord(a.Keys)
		if err != nil {
			return false, ""
		}
		if why, ok := riskyChords[c.Name]; ok {
			return true, c.Name + " would " + why
		}
		if c.Name == "enter" || c.Name == "space" {
			if commandApps.MatchString(t.App) {
				return true, "this would run a command in " + t.App
			}
			if c.Name == "enter" && messageFields.MatchString(t.ControlName) {
				return true, "Enter in “" + clip(t.ControlName, 60) + "” may send it"
			}
			return reviewName(t.ControlName, t.ControlRole)
		}
		if c.Name == "delete" && strings.EqualFold(t.ControlRole, "list item") {
			return true, "this would delete “" + clip(t.ControlName, 60) + "”"
		}
	case Type:
		if strings.ContainsAny(a.Text, "\r\n") {
			if commandApps.MatchString(t.App) {
				return true, "this would run a command in " + t.App
			}
			if messageFields.MatchString(t.ControlName) {
				return true, "a new line in “" + clip(t.ControlName, 60) + "” may send it"
			}
		}
	}
	return false, ""
}

func reviewName(name, role string) (bool, string) {
	name = strings.TrimSpace(name)
	// A long name is a headline or a document, not a command button.
	if name == "" || len([]rune(name)) > 60 || harmlessName.MatchString(name) {
		return false, ""
	}
	switch strings.ToLower(role) {
	case "edit", "document", "text", "pane", "window", "group":
		return false, ""
	}
	if riskyName.MatchString(name) {
		return true, "“" + name + "” may not be undoable"
	}
	return false, ""
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
