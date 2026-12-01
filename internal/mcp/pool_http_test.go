package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// webServer is an HTTP MCP server that can be restarted (forgetting its sessions), made to
// refuse the next few requests, and counts background GET streams.
type webServer struct {
	handler atomic.Pointer[sdk.StreamableHTTPHandler]
	fail    atomic.Int32
	gets    atomic.Int32
}

func (w *webServer) restart() {
	s := sdk.NewServer(&sdk.Implementation{Name: "web", Version: "1"}, nil)
	sdk.AddTool(s, &sdk.Tool{Name: "echo", Description: "echo"}, func(_ context.Context, _ *sdk.CallToolRequest, a echoArgs) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo " + a.Value}}}, nil, nil
	})
	w.handler.Store(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil))
}

func (w *webServer) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.gets.Add(1)
	}
	if w.fail.Add(-1) >= 0 {
		rw.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.handler.Load().ServeHTTP(rw, r)
}

func TestPoolRetriesABusyServerAndRecoversAForgottenSession(t *testing.T) {
	old := connectDelays
	connectDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { connectDelays = old }()
	w := &webServer{}
	w.restart()
	srv := httptest.NewServer(w)
	defer srv.Close()
	s := Resolved{Server: Server{Name: "web", Transport: HTTP, URL: srv.URL, Enabled: true}}

	w.fail.Store(2)
	p := NewPool()
	defer p.Close()
	rt, missing, err := p.OpenAvailable(ctxT(t), []Resolved{s}, nil)
	if err != nil || len(missing) != 0 || len(rt.Functions()) != 1 {
		t.Fatal(err, missing)
	}
	defer rt.Close()
	w.restart() // the session from the run above is now unknown
	res, err := rt.Call(ctxT(t), "web_echo", []byte(`{"value":"x"}`))
	if err != nil || res.Text != "echo x" {
		t.Fatalf("call after restart: %v %+v", err, res)
	}
	if n := w.gets.Load(); n != 0 {
		t.Fatalf("%d background streams opened", n)
	}
}

func TestRunWaitsLongerForAServerThatWorkedBefore(t *testing.T) {
	var starts atomic.Int32
	var delay atomic.Int64
	base := fake("a", &starts, "t")
	slow := base
	slow.InProcess = func() *sdk.Server {
		time.Sleep(time.Duration(delay.Load()))
		return base.InProcess()
	}
	p := NewPool()
	defer p.Close()
	if _, _, err := p.OpenAvailable(ctxT(t), []Resolved{slow}, nil); err != nil {
		t.Fatal(err)
	}
	p.Sync(nil) // dropped
	delay.Store(int64(400 * time.Millisecond))
	rt, _, starting, err := p.OpenRun(context.Background(), []Resolved{slow}, nil, 50*time.Millisecond)
	if err != nil || len(starting) != 0 || len(rt.Functions()) != 1 {
		t.Fatal(err, starting)
	}
}
