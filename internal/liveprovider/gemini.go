package liveprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The Gemini Live API (ai.google.dev/api/live): a WebSocket that takes JPEG frames (at most
// one a second) and text as realtime input and answers with function calls. Its live models
// reply in audio, which is discarded. It was written from the published reference and tested
// against a local stand-in, not yet against Google's service.

const (
	geminiEndpoint     = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"
	geminiDefaultModel = "gemini-3.8-live"
	geminiFrameGap     = time.Second
	actionFunction     = "computer_action"
)

type geminiSession struct {
	o        Options
	endpoint string
	model    string

	mu        sync.Mutex // guards conn, handle, lastFrame
	conn      *websocket.Conn
	handle    string // resumption handle: a reconnect keeps the conversation
	lastFrame time.Time
}

func newGemini(o Options) (Session, error) {
	if o.Settings.APIKey == "" {
		return nil, errors.New("Gemini Live needs a Gemini API key; save one in Settings first")
	}
	g := &geminiSession{o: o, endpoint: o.Endpoint, model: o.Settings.Model}
	if g.endpoint == "" {
		g.endpoint = geminiEndpoint
	}
	if !strings.Contains(g.model, "live") {
		g.model = geminiDefaultModel
	}
	return g, nil
}

func (g *geminiSession) Fresh() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.conn == nil && g.handle == ""
}

func (g *geminiSession) Reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropLocked()
	g.handle = ""
}

func (g *geminiSession) dropLocked() {
	if g.conn != nil {
		_ = g.conn.CloseNow()
		g.conn = nil
	}
}

func (g *geminiSession) drop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dropLocked()
}

func (g *geminiSession) Close() error { g.drop(); return nil }

// scrub keeps the key, which travels in the URL, out of every error message.
func (g *geminiSession) scrub(err error) error {
	msg := err.Error()
	for _, k := range []string{g.o.Settings.APIKey, url.QueryEscape(g.o.Settings.APIKey)} {
		msg = strings.ReplaceAll(msg, k, "[key]")
	}
	return errors.New("Gemini Live: " + firstLine(msg))
}

var actionDeclaration = map[string]any{
	"name":        actionFunction,
	"description": "Perform one computer action. The fields are those of the action protocol in the instructions.",
	"parameters": map[string]any{
		"type": "OBJECT",
		"properties": func() map[string]any {
			str, num := map[string]any{"type": "STRING"}, map[string]any{"type": "INTEGER"}
			p := map[string]any{}
			for _, k := range []string{"type", "text", "keys", "button", "direction", "window", "app", "shape", "reason", "risk", "expect"} {
				p[k] = str
			}
			for _, k := range []string{"x", "y", "to_x", "to_y", "w", "h", "amount", "ms"} {
				p[k] = num
			}
			return p
		}(),
		"required": []string{"type"},
	},
}

func (g *geminiSession) write(ctx context.Context, v any) (int, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	g.mu.Lock()
	conn := g.conn
	g.mu.Unlock()
	if conn == nil {
		return 0, errors.New("Gemini Live is not connected")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		return 0, g.scrub(err)
	}
	return len(data), nil
}

func (g *geminiSession) connect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	conn, _, err := websocket.Dial(ctx, g.endpoint+"?key="+url.QueryEscape(g.o.Settings.APIKey), &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return g.scrub(err)
	}
	conn.SetReadLimit(16 << 20)
	g.mu.Lock()
	g.conn = conn
	resume := map[string]any{}
	if g.handle != "" {
		resume["handle"] = g.handle
	}
	g.mu.Unlock()
	setup := map[string]any{"setup": map[string]any{
		"model":             "models/" + strings.TrimPrefix(g.model, "models/"),
		"generationConfig":  map[string]any{"responseModalities": []string{"AUDIO"}},
		"systemInstruction": map[string]any{"parts": []any{map[string]any{"text": g.o.System + "\n\nAct only by calling " + actionFunction + ". Never speak."}}},
		"tools":             []any{map[string]any{"functionDeclarations": []any{actionDeclaration}}},
		// Without compression a session with video ends after about two minutes.
		"contextWindowCompression": map[string]any{"slidingWindow": map[string]any{}},
		"sessionResumption":        resume,
	}}
	if _, err := g.write(ctx, setup); err != nil {
		g.drop()
		return err
	}
	for {
		m, err := g.read(ctx)
		if err != nil {
			g.drop()
			return err
		}
		if m.SetupComplete != nil {
			return nil
		}
	}
}

type geminiMessage struct {
	SetupComplete *struct{} `json:"setupComplete"`
	ServerContent *struct {
		TurnComplete bool `json:"turnComplete"`
		Interrupted  bool `json:"interrupted"`
	} `json:"serverContent"`
	ToolCall *struct {
		FunctionCalls []struct {
			ID   string          `json:"id"`
			Name string          `json:"name"`
			Args json.RawMessage `json:"args"`
		} `json:"functionCalls"`
	} `json:"toolCall"`
	GoAway           *struct{} `json:"goAway"`
	ResumptionUpdate *struct {
		NewHandle string `json:"newHandle"`
		Resumable bool   `json:"resumable"`
	} `json:"sessionResumptionUpdate"`
	Usage *struct {
		Prompt   int `json:"promptTokenCount"`
		Response int `json:"responseTokenCount"`
		Cached   int `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
}

func (g *geminiSession) read(ctx context.Context) (geminiMessage, error) {
	g.mu.Lock()
	conn := g.conn
	g.mu.Unlock()
	if conn == nil {
		return geminiMessage{}, errors.New("Gemini Live is not connected")
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return geminiMessage{}, ctx.Err()
		}
		return geminiMessage{}, g.scrub(err)
	}
	var m geminiMessage
	if json.Unmarshal(data, &m) != nil {
		return geminiMessage{}, nil // a message Phoenix does not use
	}
	if u := m.ResumptionUpdate; u != nil && u.Resumable && u.NewHandle != "" {
		g.mu.Lock()
		g.handle = u.NewHandle
		g.mu.Unlock()
	}
	return m, nil
}

// Stream sends a frame if the last one went more than a second ago.
func (g *geminiSession) Stream(ctx context.Context, jpeg []byte) error {
	g.mu.Lock()
	connected, due := g.conn != nil, time.Since(g.lastFrame) >= geminiFrameGap
	if connected && due {
		g.lastFrame = time.Now()
	}
	g.mu.Unlock()
	if !connected || !due {
		return nil
	}
	_, err := g.sendFrame(ctx, jpeg)
	return err
}

func (g *geminiSession) sendFrame(ctx context.Context, jpeg []byte) (int, error) {
	return g.write(ctx, map[string]any{"realtimeInput": map[string]any{"video": map[string]any{
		"data": base64.StdEncoding.EncodeToString(jpeg), "mimeType": "image/jpeg"}}})
}

func (g *geminiSession) Turn(ctx context.Context, t Turn, calls chan<- Call) (Usage, error) {
	g.mu.Lock()
	connected := g.conn != nil
	g.mu.Unlock()
	if !connected {
		if err := g.connect(ctx); err != nil {
			return Usage{}, err
		}
	}
	var usage Usage
	for _, img := range t.Images {
		n, err := g.sendFrame(ctx, img.JPEG)
		if err != nil {
			g.drop()
			return usage, err
		}
		usage.BytesSent += n
		g.mu.Lock()
		g.lastFrame = time.Now()
		g.mu.Unlock()
	}
	n, err := g.write(ctx, map[string]any{"realtimeInput": map[string]any{"text": t.Text}})
	if err != nil {
		g.drop()
		return usage, err
	}
	usage.BytesSent += n
	for {
		m, err := g.read(ctx)
		if err != nil {
			// A cancelled read closes the socket; the next turn resumes the conversation.
			g.drop()
			return usage, err
		}
		if u := m.Usage; u != nil {
			usage.InputTokens, usage.OutputTokens, usage.CachedTokens, usage.Reported = u.Prompt, u.Response, u.Cached, true
		}
		if m.ToolCall != nil {
			for _, fc := range m.ToolCall.FunctionCalls {
				id, name := fc.ID, fc.Name
				reply := func(result string) {
					_, _ = g.write(ctx, map[string]any{"toolResponse": map[string]any{"functionResponses": []any{
						map[string]any{"id": id, "name": name, "response": map[string]any{"result": result}}}}})
				}
				if name != actionFunction {
					reply("unknown function")
					continue
				}
				select {
				case calls <- Call{Raw: fc.Args, Reply: reply}:
				case <-ctx.Done():
					g.drop()
					return usage, ctx.Err()
				}
			}
		}
		if m.GoAway != nil {
			g.drop() // reconnect with the handle on the next turn
			return usage, nil
		}
		if m.ServerContent != nil && m.ServerContent.TurnComplete {
			return usage, nil
		}
	}
}
