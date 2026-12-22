package liveprovider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"phoenix/internal/provider"
)

const testKey = "test-key+with/specials=1234"

// runTurn runs one turn, answering every action, and returns the actions received.
func runTurn(t *testing.T, ctx context.Context, s Session, in Turn) ([]string, Usage, error) {
	t.Helper()
	calls := make(chan Call, 16)
	var got []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range calls {
			got = append(got, string(c.Raw))
			if c.Reply != nil {
				c.Reply("done, the screen changed")
			}
		}
	}()
	usage, err := s.Turn(ctx, in, calls)
	close(calls)
	<-done
	return got, usage, err
}

// geminiStandIn speaks just enough of the Live API, as published, to exercise the adapter.
type geminiStandIn struct {
	mu       sync.Mutex
	messages []map[string]any
	setups   []map[string]any
	keys     []string
	stall    bool // never finish a turn
}

func (g *geminiStandIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 20)
	ctx := r.Context()
	send := func(v string) { _ = conn.Write(ctx, websocket.MessageText, []byte(v)) }
	read := func() (map[string]any, bool) {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return nil, false
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		g.mu.Lock()
		g.messages = append(g.messages, m)
		g.mu.Unlock()
		return m, true
	}
	setup, ok := read()
	if !ok {
		return
	}
	g.mu.Lock()
	g.setups = append(g.setups, setup)
	g.keys = append(g.keys, r.URL.Query().Get("key"))
	stall := g.stall
	g.mu.Unlock()
	send(`{"setupComplete":{}}`)
	send(`{"sessionResumptionUpdate":{"newHandle":"resume-me","resumable":true}}`)
	for {
		m, ok := read()
		if !ok {
			return
		}
		input, _ := m["realtimeInput"].(map[string]any)
		if _, isText := input["text"]; !isText || stall {
			continue
		}
		send(`{"toolCall":{"functionCalls":[{"id":"c1","name":"computer_action","args":{"type":"click","x":5,"y":6}}]}}`)
		if _, ok := read(); !ok { // the tool response
			return
		}
		send(`{"usageMetadata":{"promptTokenCount":100,"responseTokenCount":7,"cachedContentTokenCount":40}}`)
		send(`{"serverContent":{"turnComplete":true}}`)
	}
}

func newGeminiTest(t *testing.T, stand *geminiStandIn) Session {
	t.Helper()
	server := httptest.NewServer(stand)
	t.Cleanup(server.Close)
	s, err := Open(Options{Engine: "gemini-live", Settings: provider.Settings{APIKey: testKey}, System: "system text",
		Endpoint: "ws" + strings.TrimPrefix(server.URL, "http")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestGeminiTurnSendsFramesAndAnswersFunctionCalls(t *testing.T) {
	stand := &geminiStandIn{}
	s := newGeminiTest(t, stand)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !s.Fresh() {
		t.Fatal("a new session remembers nothing")
	}
	got, usage, err := runTurn(t, ctx, s, Turn{Text: "go", Images: []Image{{JPEG: []byte{0xff, 0xd8, 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], `"click"`) {
		t.Fatalf("actions %v", got)
	}
	if usage.InputTokens != 100 || usage.CachedTokens != 40 || !usage.Reported || usage.BytesSent == 0 {
		t.Errorf("usage %+v", usage)
	}
	if s.Fresh() {
		t.Error("after a turn the conversation exists")
	}
	stand.mu.Lock()
	defer stand.mu.Unlock()
	all, _ := json.Marshal(stand.messages)
	for _, want := range []string{`"models/gemini-3.8-live"`, "system text", "computer_action", "contextWindowCompression",
		`"mimeType":"image/jpeg"`, `"text":"go"`, `"toolResponse"`, `"id":"c1"`} {
		if !strings.Contains(string(all), want) {
			t.Errorf("never sent %s", want)
		}
	}
	if stand.keys[0] != testKey {
		t.Errorf("key arrived as %q", stand.keys[0])
	}
}

func TestGeminiCancelDropsAndResumesTheConversation(t *testing.T) {
	stand := &geminiStandIn{stall: true}
	s := newGeminiTest(t, stand)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, _, err := runTurn(t, ctx, s, Turn{Text: "go"}); err == nil {
		t.Fatal("a cancelled turn must report it")
	}
	if time.Since(started) > 2*time.Second {
		t.Error("cancellation was slow")
	}
	stand.mu.Lock()
	stand.stall = false
	stand.mu.Unlock()
	again, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	if _, _, err := runTurn(t, again, s, Turn{Text: "go on"}); err != nil {
		t.Fatal(err)
	}
	stand.mu.Lock()
	defer stand.mu.Unlock()
	second, _ := json.Marshal(stand.setups[len(stand.setups)-1])
	if len(stand.setups) != 2 || !strings.Contains(string(second), `"handle":"resume-me"`) {
		t.Errorf("did not resume: %d connections, %s", len(stand.setups), second)
	}
}

func TestGeminiKeyNeverAppearsInErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer server.Close()
	// One endpoint that refuses, one that cannot be reached at all.
	for _, endpoint := range []string{"ws" + strings.TrimPrefix(server.URL, "http"), "ws://127.0.0.1:1"} {
		s, err := Open(Options{Engine: "gemini-live", Settings: provider.Settings{APIKey: testKey}, Endpoint: endpoint})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _, err = runTurn(t, ctx, s, Turn{Text: "go"})
		cancel()
		if err == nil || strings.Contains(err.Error(), "test-key") {
			t.Errorf("error %v", err)
		}
	}
}

func TestScreenshotLoopSendsThePictureAndParsesActions(t *testing.T) {
	var body []byte
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		body, _ = io.ReadAll(r.Body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range []string{`{"type":"cli`, `ck","x":1,"y":2}` + "\n" + `{"type":"wait_for_`, `change"}`} {
			data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": piece}}}})
			_, _ = io.WriteString(w, "data: "+string(data)+"\n\n")
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	s, err := Open(Options{Engine: string(provider.Gemini), System: "rules",
		Settings: provider.Settings{APIKey: testKey, Model: "vision-model", BaseURL: server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, usage, err := runTurn(t, ctx, s, Turn{Text: "look", Images: []Image{{JPEG: []byte{0xff, 0xd8, 9}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[0], "click") || !strings.Contains(got[1], "wait_for_change") {
		t.Fatalf("actions %q", got)
	}
	if !s.Fresh() || usage.BytesSent == 0 {
		t.Error("each request stands alone and is measured")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{`"vision-model"`, `data:image/jpeg;base64,`, `"rules"`, `"look"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("request lacks %s: %s", want, body)
		}
	}
}

func TestEnginesNeedWhatTheySay(t *testing.T) {
	for _, engine := range []string{"gemini-live", string(provider.OpenRouter)} {
		if _, err := Open(Options{Engine: engine}); err == nil {
			t.Errorf("%s opened without a key", engine)
		}
	}
	if _, err := Open(Options{Engine: "nonsense"}); err == nil {
		t.Error("an unknown engine opened")
	}
	for _, c := range Capabilities() {
		if c.Level == LevelA && c.Engine != "gemini-live" {
			t.Errorf("%s claims native streaming", c.Engine)
		}
	}
}
