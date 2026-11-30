package desktop

import (
	"errors"
	"regexp"
	"strings"
)

// The never-touch list: password managers, credential prompts and banking. The agent cannot
// see or operate them. It is a fixed, name-based list, so it errs toward blocking and will not
// recognise every bank.

var (
	blockedApps = regexp.MustCompile(`(?i)^(1password|bitwarden|keepass(xc)?|lastpass|dashlane|enpass|protonpass|proton pass|keeper(passwordmanager)?|nordpass|roboform|credentialuibroker|consent)(\.exe)?$`)
	// Matched against window titles (a browser window shows the page title).
	blockedTitle = regexp.MustCompile(`(?i)\b(1password|bitwarden|keepass(xc)?|lastpass|dashlane|nordpass|password manager|credential manager|windows security|online banking|internet banking|net ?banking|bank|paypal)\b`)
	blockedHost  = regexp.MustCompile(`(?i)(^|\.)(1password\.(com|eu|ca)|bitwarden\.(com|eu)|lastpass\.com|dashlane\.com|nordpass\.com|passwords\.google\.com|paypal\.com|wise\.com|revolut\.com)$|(^|\.)([a-z0-9-]*bank(ing)?)\.`)
)

// ErrNeverTouch is what the model reads when something is on the list.
var ErrNeverTouch = errors.New("this is on Phoenix's never-touch list (banking and password managers). Do not try another way; tell the user to do this part themselves")

// errPasswordField refuses keyboard input into a password box.
var errPasswordField = errors.New("Phoenix will not type, paste or press keys into a password field; ask the user to do it")

// BlockedWindow reports whether a window is off limits.
func BlockedWindow(app, title string) bool {
	return blockedApps.MatchString(strings.TrimSpace(app)) || blockedTitle.MatchString(title)
}

// BlockedHost reports whether a web address is off limits to the browser tools.
func BlockedHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	return blockedHost.MatchString(strings.TrimSuffix(host, "."))
}

// typesText reports whether a key chord would put something into the focused field.
func typesText(chord string) bool {
	chord = strings.ToLower(chord)
	if chord == "ctrl+v" || chord == "shift+insert" {
		return true
	}
	parts := strings.Split(chord, "+")
	last := parts[len(parts)-1]
	for _, p := range parts[:len(parts)-1] {
		if p != "shift" {
			return false
		}
	}
	return len(last) == 1 || last == "space" || last == "backspace" || last == "delete" || last == "enter"
}
