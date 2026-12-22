package control_test

import (
	"testing"
	"time"

	"phoenix/internal/control"
)

func TestDetectorTellsTheUserFromPhoenix(t *testing.T) {
	const marker = 42
	now := time.Now()
	d := control.Detector{Marker: marker}
	if d.Mouse(0, 0, true, marker, now) != control.None || d.Key(0x41, true, marker, now) != control.None {
		t.Fatal("Phoenix's own input read as the user's")
	}
	// Sensor jitter stays quiet; real movement does not.
	if d.Mouse(3, 2, true, 0, now) != control.None {
		t.Error("a few pixels of jitter took over")
	}
	if d.Mouse(20, 0, true, 0, now.Add(50*time.Millisecond)) != control.TookMouse {
		t.Error("real movement was ignored")
	}
	if d.Mouse(20, 0, false, 0, now) != control.TookMouse {
		t.Error("a click was ignored")
	}
	if d.Key(0x41, false, 0, now) != control.None {
		t.Error("releasing a key is not a new action")
	}
	if d.Key(0x41, true, 0, now) != control.TookKeyboard {
		t.Error("typing was ignored")
	}
	if d.Key(0x1b, true, 0, now) != control.TookKeyboard {
		t.Error("one Escape pauses")
	}
	if d.Key(0x1b, true, 0, now.Add(400*time.Millisecond)) != control.StopRequested {
		t.Error("double Escape must stop")
	}
	if d.Key(0x1b, true, 0, now.Add(5*time.Second)) == control.StopRequested {
		t.Error("two slow Escapes are not a stop")
	}
	chord := control.Detector{Marker: marker}
	chord.Key(0xa2, true, 0, now)
	chord.Key(0xa4, true, 0, now)
	if chord.Key(0x1b, true, 0, now) != control.StopRequested {
		t.Error("Ctrl+Alt+Esc must stop")
	}
	const f12 = 0x7b
	extra := control.Detector{Marker: marker, StopKey: f12}
	extra.Key(0xa2, true, 0, now)
	extra.Key(0xa4, true, 0, now)
	if extra.Key(f12, true, 0, now) != control.StopRequested || extra.Key(0x1b, true, 0, now) != control.StopRequested {
		t.Error("the chosen key must stop, and Escape must still work")
	}
}
