package live

import (
	"context"
	"image"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
)

// Screen is continuous perception. *perception.Engine implements it.
type Screen interface {
	Snapshot(ctx context.Context) (*perception.Frame, error)
	Version() uint64
	Settle(ctx context.Context, since uint64, reaction, quiet, limit time.Duration) (bool, error)
	Stats() (captures uint64, activity float64, backend string)
}

// Control is what accessibility says about one control.
type Control struct {
	Name     string
	Role     string
	Password bool
}

// Computer is everything that touches the desktop. Input goes through an emergency latch.
type Computer interface {
	action.Input
	Open()     // allow input
	Trip()     // refuse input at once; safe to call from an input hook
	Halt()     // Trip and release everything held
	Release()  // release everything held
	Held() int // buttons and keys currently down
	Foreground() uintptr
	Window(handle uintptr) (perception.Window, bool)
	WindowAt(p image.Point) (perception.Window, bool)
	Focus(handle uintptr) error
	Launch(ctx context.Context, name string) (string, error)
	ControlAt(p image.Point) (Control, error)
	FocusedControl() (Control, error)
}

// Mark is something drawn on the desktop for the user. Coordinates are physical.
type Mark struct {
	Shape string          `json:"shape"`
	Rect  image.Rectangle `json:"rect"`
	Text  string          `json:"text"`
}

// Review is a consequential step waiting for the user's decision.
type Review struct {
	ID     uint64          `json:"id"`
	Action string          `json:"action"`
	Reason string          `json:"reason"`
	App    string          `json:"app"`
	Target image.Rectangle `json:"-"`
}

// Status is a snapshot for the panel and the on-screen indicator.
type Status struct {
	Session     string             `json:"session"`
	State       State              `json:"state"`
	Mode        Mode               `json:"mode"`
	Generation  uint64             `json:"generation"`
	Objective   string             `json:"objective"`
	Instruction string             `json:"instruction"`
	Message     string             `json:"message"` // why it is waiting, or how it ended
	Action      string             `json:"action"`  // the current or last step
	App         string             `json:"app"`     // the application in front
	Engine      string             `json:"engine"`
	Level       liveprovider.Level `json:"level"`
	LevelNote   string             `json:"levelNote"`
	Turns       int                `json:"turns"`
	Actions     int                `json:"actions"`
	Usage       liveprovider.Usage `json:"usage"`
	Review      *Review            `json:"review,omitempty"`
}

// Note is one line of the session's visible log.
type Note struct {
	Kind string `json:"kind"` // "you", "agent", "action", "problem"
	Text string `json:"text"`
}

// UI shows the session to the user. Implementations must not block.
type UI interface {
	Status(Status)
	Note(Note)
	Cursor(p image.Point)
	Pulse(p image.Point)
	Annotate(Mark)
	ClearMarks()
	// Avoid moves Phoenix's own windows off a desktop point and reports whether it could.
	Avoid(p image.Point) bool
}
