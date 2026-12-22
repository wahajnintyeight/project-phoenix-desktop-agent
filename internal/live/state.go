// Package live runs a real-time computer-use session: it watches the shared screen, asks a
// model what to do, checks and carries out each action, verifies the result, and gives way
// to the user at once.
package live

import "slices"

// State is where a session is in its life.
type State string

const (
	Idle                  State = "idle"
	Starting              State = "starting"
	Observing             State = "observing"
	Thinking              State = "thinking"
	Acting                State = "acting"
	Verifying             State = "verifying"
	WaitingForApplication State = "waiting_for_application"
	WaitingForUser        State = "waiting_for_user"
	Paused                State = "paused"
	Interrupted           State = "interrupted"
	Recovering            State = "recovering"
	Completed             State = "completed"
	Failed                State = "failed"
	Stopping              State = "stopping"
	Stopped               State = "stopped"
)

// transitions lists where each state may go. Every state a session can be in may go to
// Stopping.
var transitions = map[State][]State{
	Idle:     {Starting},
	Starting: {Observing, Paused, Interrupted, Failed, Stopping},
	Observing: {Thinking, WaitingForUser, WaitingForApplication, Paused, Interrupted, Recovering,
		Failed, Stopping},
	Thinking: {Acting, Observing, Verifying, WaitingForUser, WaitingForApplication, Completed, Paused,
		Interrupted, Recovering, Failed, Stopping},
	Acting: {Verifying, Thinking, Observing, WaitingForUser, Paused, Interrupted, Recovering, Failed,
		Stopping},
	Verifying: {Thinking, Acting, Observing, WaitingForUser, WaitingForApplication, Completed, Paused,
		Interrupted, Recovering, Failed, Stopping},
	WaitingForApplication: {Observing, Verifying, Thinking, Acting, WaitingForUser, Paused, Interrupted,
		Recovering, Failed, Stopping},
	WaitingForUser: {Observing, Thinking, Acting, Verifying, Paused, Interrupted, Failed, Stopping},
	Paused:         {Observing, Interrupted, Stopping},
	Interrupted:    {Observing, Paused, Stopping},
	Recovering:     {Observing, Paused, WaitingForUser, Interrupted, Failed, Stopping},
	Completed:      {Observing, Paused, Stopping},
	Failed:         {Stopping},
	Stopping:       {Stopped},
	Stopped:        {Starting},
}

// CanMove reports whether a transition is allowed.
func CanMove(from, to State) bool { return from == to || slices.Contains(transitions[from], to) }

// Holding reports states in which the session waits for the user and sends no input.
func (s State) Holding() bool {
	return s == Paused || s == Interrupted || s == WaitingForUser || s == Completed
}

// Mode is whether Phoenix operates the computer or only shows the user how.
type Mode string

const (
	Act   Mode = "act"
	Guide Mode = "guide"
)
