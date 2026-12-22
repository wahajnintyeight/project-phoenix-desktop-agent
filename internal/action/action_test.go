package action

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStreamDeliversObjectsAsTheyComplete(t *testing.T) {
	var s Stream
	if got := s.Feed("Sure!\n```json\n{\"type\":\"click\",\"x\":1,"); len(got) != 0 {
		t.Fatalf("an unfinished object was delivered: %s", got)
	}
	got := s.Feed("\"y\":2}\n{\"type\":\"type\",\"text\":\"a } brace and a \\\" quote {\"}")
	if len(got) != 2 {
		t.Fatalf("want both objects, got %s", got)
	}
	a, err := Parse(got[1])
	if err != nil || a.Text != `a } brace and a " quote {` {
		t.Fatalf("braces inside strings: %q %v", a.Text, err)
	}
	wrapped := (&Stream{}).Feed(`{"actions":[{"type":"move","x":1,"y":1},{"type":"clear_annotations"}]}`)
	if len(wrapped) != 2 {
		t.Fatalf("a wrapper should unwrap: %s", wrapped)
	}
	var big Stream
	if got := big.Feed(`{"type":"type","text":"` + strings.Repeat("a", maxObject+100) + `"}`); len(got) != 0 {
		t.Fatal("an oversized object must be dropped, not truncated")
	}
	if got := big.Feed(`{"type":"pause"}`); len(got) != 1 {
		t.Fatal("the stream must recover after dropping one")
	}
}

func TestParseRefusesUnknownActions(t *testing.T) {
	for _, raw := range []string{`{"type":"run_shell","text":"del *"}`, `{"type":""}`, `[1]`} {
		if _, err := Parse(json.RawMessage(raw)); err == nil {
			t.Errorf("%s was accepted", raw)
		}
	}
	a, err := Parse(json.RawMessage(`{"type":"Click","x":1,"y":2,"sessionId":"forged","generation":99}`))
	if err != nil || a.Type != Click || a.SessionID != "" || a.Generation != 0 {
		t.Errorf("the model must not stamp its own actions: %+v %v", a, err)
	}
}

func TestCheckRefusesBadCoordinatesAndKeys(t *testing.T) {
	size := image.Pt(100, 50)
	check := func(raw string) error {
		a, err := Parse(json.RawMessage(raw))
		if err != nil {
			return err
		}
		return Check(a, size)
	}
	for _, bad := range []string{
		`{"type":"click"}`, `{"type":"click","x":100,"y":1}`, `{"type":"click","x":-1,"y":1}`,
		`{"type":"drag","x":1,"y":1}`, `{"type":"scroll","x":1,"y":1,"direction":"sideways"}`,
		`{"type":"key_press","keys":"ctrl+alt+delete"}`, `{"type":"shortcut","keys":"win+l"}`,
		`{"type":"key_down","keys":"ctrl+a"}`, `{"type":"type","text":""}`, `{"type":"complete"}`,
		`{"type":"focus_window","window":"Notepad"}`,
	} {
		if check(bad) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, good := range []string{
		`{"type":"click","x":99,"y":49}`, `{"type":"shortcut","keys":"Ctrl+Shift+S"}`,
		`{"type":"scroll","x":1,"y":1,"direction":"down","amount":3}`, `{"type":"mouse_up"}`,
	} {
		if err := check(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
}

func TestGuardRefusesStaleAndRepeatedActions(t *testing.T) {
	now := time.Now()
	g := Guard{SessionID: "s", Generation: 2}
	a := Action{Type: Click, SessionID: "s", Generation: 2, ActionID: 5, Expires: now.Add(time.Second)}
	if err := g.Admit(a, now); err != nil {
		t.Fatal(err)
	}
	other, old, again, expired := a, a, a, a
	other.SessionID, other.ActionID = "t", 6
	old.Generation, old.ActionID = 1, 6
	expired.ActionID, expired.Expires = 6, now.Add(-time.Second)
	for name, bad := range map[string]Action{"session": other, "generation": old, "duplicate": again, "expired": expired} {
		if g.Admit(bad, now) == nil {
			t.Errorf("%s was admitted", name)
		}
	}
}

func TestReviewAsksBeforeConsequentialSteps(t *testing.T) {
	click := Action{Type: Click}
	key := func(k string) Action { return Action{Type: KeyPress, Keys: k} }
	for name, c := range map[string]struct {
		a   Action
		t   Target
		ask bool
	}{
		"send button":      {click, Target{ControlName: "Send", ControlRole: "button"}, true},
		"delete menu item": {click, Target{ControlName: "Delete permanently", ControlRole: "menu item"}, true},
		"a document":       {click, Target{ControlName: "Send", ControlRole: "edit"}, false},
		"a search button":  {click, Target{ControlName: "Search", ControlRole: "button"}, false},
		"ordinary button":  {click, Target{ControlName: "Bold", ControlRole: "button"}, false},
		"enter in a shell": {key("enter"), Target{App: "powershell.exe"}, true},
		"enter in chat":    {key("enter"), Target{ControlName: "Write a message", ControlRole: "edit"}, true},
		"enter in editor":  {key("enter"), Target{ControlName: "Text Editor", ControlRole: "edit"}, false},
		"shift+delete":     {key("shift+delete"), Target{}, true},
		"copy":             {key("ctrl+c"), Target{}, false},
		"newline in chat":  {Action{Type: Type, Text: "hi\n"}, Target{ControlName: "Reply"}, true},
		"model says risky": {Action{Type: Click, Risk: "publishes the post"}, Target{}, true},
		"model says none":  {Action{Type: Click, Risk: "none"}, Target{}, false},
	} {
		if ask, why := Review(c.a, c.t); ask != c.ask {
			t.Errorf("%s: ask=%v (%s)", name, ask, why)
		}
	}
}

func TestStallEscalatesAndResets(t *testing.T) {
	var s Stall
	var last Verdict
	for range 5 {
		last = s.Record("click 1,1", false)
	}
	if last != GiveUp {
		t.Errorf("five identical failures: %v", last)
	}
	if s.Record("click 1,1", true) != Progressing || s.Record("click 1,1", false) != Progressing {
		t.Error("progress must clear the history")
	}
}

type recorder struct {
	log  []string
	fail error
	at   image.Point
}

func (r *recorder) note(s string) error {
	r.log = append(r.log, s)
	return r.fail
}

func (r *recorder) Move(p image.Point) error { r.at = p; return r.note("move") }
func (r *recorder) Button(b string, down bool) error {
	return r.note(b + map[bool]string{true: " down", false: " up"}[down])
}
func (r *recorder) Wheel(int, bool) error { return r.note("wheel") }
func (r *recorder) Key(_ uint16, down bool) error {
	return r.note(map[bool]string{true: "key down", false: "key up"}[down])
}
func (r *recorder) Rune(rune) error       { return r.note("rune") }
func (r *recorder) Position() image.Point { return r.at }

func TestDragAlwaysReleasesTheButton(t *testing.T) {
	r := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	moves := 0
	e := Executor{Input: r, Speed: Natural, Moved: func(image.Point) {
		if moves++; moves == 8 {
			cancel() // the user steps in mid-drag
		}
	}}
	err := e.Run(ctx, Action{Type: Drag}, image.Pt(0, 0), image.Pt(600, 0))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	down, up := slices.Index(r.log, "left down"), slices.Index(r.log, "left up")
	if down >= 0 && up < down {
		t.Errorf("the button stayed down: %v", r.log)
	}
}

func TestShortcutPressesAndReleasesInOrder(t *testing.T) {
	r := &recorder{}
	e := Executor{Input: r, Speed: Instant}
	if err := e.Run(context.Background(), Action{Type: Shortcut, Keys: "ctrl+shift+s"}, image.Point{}, image.Point{}); err != nil {
		t.Fatal(err)
	}
	want := []string{"key down", "key down", "key down", "key up", "key up", "key up"}
	if !slices.Equal(r.log, want) {
		t.Errorf("%v", r.log)
	}
}
