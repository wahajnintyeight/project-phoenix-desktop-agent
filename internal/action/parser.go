package action

import (
	"encoding/json"
	"errors"
	"strings"
)

const maxObject = 32 << 10

// Stream pulls complete top-level JSON objects out of a model's streamed text, so the first
// action can run while the rest are still being written. Text around the objects (prose, code
// fences, array brackets) is ignored.
type Stream struct {
	buf      strings.Builder
	depth    int
	inString bool
	escaped  bool
	overflow bool
}

// Feed adds text and returns the objects it completed, in order.
func (s *Stream) Feed(chunk string) []json.RawMessage {
	var out []json.RawMessage
	for i := 0; i < len(chunk); i++ {
		c := chunk[i]
		if s.depth == 0 {
			if c == '{' {
				s.depth, s.inString, s.escaped, s.overflow = 1, false, false, false
				s.buf.Reset()
				s.buf.WriteByte(c)
			}
			continue
		}
		if s.buf.Len() >= maxObject {
			s.overflow = true
		} else {
			s.buf.WriteByte(c)
		}
		switch {
		case s.escaped:
			s.escaped = false
		case s.inString && c == '\\':
			s.escaped = true
		case c == '"':
			s.inString = !s.inString
		case s.inString:
		case c == '{':
			s.depth++
		case c == '}':
			if s.depth--; s.depth == 0 && !s.overflow {
				out = append(out, expand([]byte(s.buf.String()))...)
			}
		}
	}
	return out
}

// expand unwraps {"actions":[...]}, which some models prefer to one object a line.
func expand(raw []byte) []json.RawMessage {
	var wrapper struct {
		Type    string            `json:"type"`
		Actions []json.RawMessage `json:"actions"`
	}
	if json.Unmarshal(raw, &wrapper) == nil && wrapper.Type == "" && len(wrapper.Actions) > 0 {
		return wrapper.Actions
	}
	return []json.RawMessage{append(json.RawMessage(nil), raw...)}
}

// Parse reads one action object and drops anything the model has no business setting.
func Parse(raw json.RawMessage) (Action, error) {
	var a Action
	if err := json.Unmarshal(raw, &a); err != nil {
		return Action{}, errors.New("that is not a valid action object")
	}
	a.Type = Kind(strings.ToLower(strings.TrimSpace(string(a.Type))))
	if classes[a.Type] == 0 {
		return Action{}, errors.New("unknown action type " + string(a.Type))
	}
	return a, nil
}
