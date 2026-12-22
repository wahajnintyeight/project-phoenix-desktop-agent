package action

import (
	"fmt"
	"strconv"
	"strings"
)

var modifierKeys = map[string]uint16{"ctrl": 0x11, "control": 0x11, "shift": 0x10, "alt": 0x12, "win": 0x5b, "meta": 0x5b, "super": 0x5b}

var namedKeys = map[string]uint16{
	"enter": 0x0d, "return": 0x0d, "escape": 0x1b, "esc": 0x1b, "tab": 0x09, "space": 0x20,
	"backspace": 0x08, "delete": 0x2e, "del": 0x2e, "insert": 0x2d, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pagedown": 0x22, "up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27,
	"menu": 0x5d, "apps": 0x5d, "printscreen": 0x2c,
	"plus": 0xbb, "=": 0xbb, "minus": 0xbd, "-": 0xbd, ",": 0xbc, "comma": 0xbc, ".": 0xbe, "period": 0xbe,
	"/": 0xbf, "slash": 0xbf, ";": 0xba, "'": 0xde, "[": 0xdb, "]": 0xdd, "\\": 0xdc, "`": 0xc0,
}

// Chord is a parsed key combination: modifiers first, at most one other key, in press order.
type Chord struct {
	Keys []uint16
	Name string // normalized, for example "ctrl+shift+s"
}

// ParseChord reads "ctrl+s", "enter", "shift+tab" or "win".
func ParseChord(s string) (Chord, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 40 {
		return Chord{}, fmt.Errorf("unsupported key combination %q", s)
	}
	if s == "+" {
		s = "plus"
	} else if strings.HasSuffix(s, "++") {
		s = strings.TrimSuffix(s, "+") + "plus"
	}
	parts := strings.Split(s, "+")
	if len(parts) > 4 {
		return Chord{}, fmt.Errorf("unsupported key combination %q", s)
	}
	var c Chord
	seen := map[uint16]bool{}
	names := make([]string, 0, len(parts))
	for i, p := range parts {
		p = strings.TrimSpace(p)
		key, modifier := modifierKeys[p]
		if !modifier {
			if i != len(parts)-1 {
				return Chord{}, fmt.Errorf("unsupported key combination %q: only modifiers may come first", s)
			}
			key = keyCode(p)
		}
		if key == 0 || seen[key] {
			return Chord{}, fmt.Errorf("unsupported key combination %q", s)
		}
		seen[key] = true
		c.Keys = append(c.Keys, key)
		names = append(names, canonical(p))
	}
	c.Name = strings.Join(names, "+")
	return c, nil
}

func canonical(p string) string {
	switch p {
	case "control":
		return "ctrl"
	case "meta", "super":
		return "win"
	case "return":
		return "enter"
	case "esc":
		return "escape"
	case "del":
		return "delete"
	}
	return p
}

func keyCode(p string) uint16 {
	if len(p) == 1 && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= '0' && p[0] <= '9') {
		return uint16(strings.ToUpper(p)[0])
	}
	if len(p) > 1 && p[0] == 'f' {
		if n, err := strconv.Atoi(p[1:]); err == nil && n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1)
		}
	}
	return namedKeys[p]
}
