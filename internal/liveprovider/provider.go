// Package liveprovider connects a live session to a model. Every adapter takes observations
// and streams back actions; they differ in how much the model remembers and how pictures
// reach it.
package liveprovider

import (
	"context"
	"encoding/json"
	"errors"

	"phoenix/internal/action"
	"phoenix/internal/provider"
)

// Level says honestly how the model sees the screen.
type Level string

const (
	// LevelA streams pictures and text into one open connection while the model works.
	LevelA Level = "A"
	// LevelB keeps one conversation open and adds a screenshot to it each turn.
	LevelB Level = "B"
	// LevelC sends a fresh request with a screenshot and a summary each turn.
	LevelC Level = "C"
)

// Capability describes one engine for the settings and status display.
type Capability struct {
	Engine   string      `json:"engine"`
	Name     string      `json:"name"`
	Provider provider.ID `json:"provider"`
	Level    Level       `json:"level"`
	Summary  string      `json:"summary"`
	Note     string      `json:"note"`
}

const (
	levelASummary = "Native streaming: frames (at most 1 a second) and text go into one open connection."
	levelBSummary = "Incremental visual session: one conversation, a new screenshot each turn. Not video."
	levelCSummary = "Screenshot loop: each turn is a separate request with one screenshot and a summary. Not video."
)

// Capabilities lists the engines Phoenix has, best first.
func Capabilities() []Capability {
	out := []Capability{
		{Engine: "gemini-live", Name: "Gemini Live", Provider: provider.Gemini, Level: LevelA, Summary: levelASummary,
			Note: "Needs a Gemini API key. Live models answer in audio, which Phoenix discards; audio output is still billed. Not yet verified against the real service."},
		{Engine: "claude", Name: "Claude Code", Provider: provider.Claude, Level: LevelB, Summary: levelBSummary,
			Note: "Uses your Claude sign-in or API key. Streaming input on the command line is only lightly documented by Anthropic."},
		{Engine: "codex", Name: "Codex", Provider: provider.Codex, Level: LevelB, Summary: levelBSummary,
			Note: "Uses `codex app-server`, which OpenAI marks experimental."},
	}
	for _, s := range provider.HTTPSpecs {
		out = append(out, Capability{Engine: string(s.ID), Name: s.Name, Provider: s.ID, Level: LevelC, Summary: levelCSummary,
			Note: "Needs an API key and a model that accepts images."})
	}
	return out
}

// CapabilityFor finds an engine.
func CapabilityFor(engine string) (Capability, bool) {
	for _, c := range Capabilities() {
		if c.Engine == engine {
			return c, true
		}
	}
	return Capability{}, false
}

// Image is one picture for the model.
type Image struct {
	JPEG  []byte
	Label string // "desktop", "region"
}

// Turn is one observation and whatever the model needs to read with it.
type Turn struct {
	Text   string
	Images []Image
}

// Call is one action object from the model. Reply, when set, hands the outcome back to it
// and must be called exactly once.
type Call struct {
	Raw   json.RawMessage
	Reply func(result string)
}

// Usage is what a turn cost, as far as the provider says.
type Usage struct {
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	CachedTokens int     `json:"cachedTokens"`
	CostUSD      float64 `json:"costUsd"`
	Reported     bool    `json:"reported"`
	BytesSent    int     `json:"bytesSent"`
}

// Session is one conversation with a model. Turn and Reset are called from one goroutine at a
// time.
type Session interface {
	// Fresh reports that the model remembers nothing yet, so the next turn must carry the
	// whole brief.
	Fresh() bool
	// Turn sends an observation and delivers the model's actions on calls as they arrive. It
	// returns when the model has finished its turn or ctx ends.
	Turn(ctx context.Context, t Turn, calls chan<- Call) (Usage, error)
	// Reset drops the conversation, to bound its size.
	Reset()
	Close() error
}

// Streamer is implemented by Level A sessions: frames may be sent while a turn is running.
type Streamer interface {
	Stream(ctx context.Context, jpeg []byte) error
}

// Options configures a session.
type Options struct {
	Engine   string
	Settings provider.Settings
	System   string // the live system prompt
	Endpoint string // tests point Gemini Live at a local server
}

// Open creates the session for an engine. Nothing is contacted until the first turn.
func Open(o Options) (Session, error) {
	cap, ok := CapabilityFor(o.Engine)
	if !ok {
		return nil, errors.New("unknown live engine " + o.Engine)
	}
	switch o.Engine {
	case "gemini-live":
		return newGemini(o)
	case "claude":
		return &claudeSession{o: o}, nil
	case "codex":
		return &codexSession{o: o}, nil
	}
	return newCompat(cap.Provider, o)
}

// emit feeds streamed text through the parser and delivers complete actions.
func emit(ctx context.Context, parser *action.Stream, text string, calls chan<- Call) {
	for _, raw := range parser.Feed(text) {
		select {
		case calls <- Call{Raw: raw}:
		case <-ctx.Done():
			return
		}
	}
}
