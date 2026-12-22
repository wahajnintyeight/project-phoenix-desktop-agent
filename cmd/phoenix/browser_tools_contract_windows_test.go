//go:build windows

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"phoenix/internal/browser"
)

type noInvoker struct{}

func (noInvoker) Invoke(context.Context, browser.Call) (browser.Output, error) {
	return browser.Output{}, context.Canceled
}

// sampleArgument gives a plausible valid value for a tool argument by name.
func sampleArgument(name string) any {
	switch name {
	case "tab_id", "amount", "timeout_ms", "depth", "offset", "limit":
		if name == "tab_id" {
			return 1
		}
		return 0
	case "ref", "from_ref", "to_ref":
		return "@sabc123:e1"
	case "url":
		return "https://example.com/"
	case "direction":
		return "down"
	case "key":
		return "Enter"
	case "selector":
		return "body"
	case "file":
		return "resume"
	case "fields":
		return []map[string]string{{"ref": "@sabc123:e1", "value": "x"}}
	}
	return "x"
}

// Every tool the model is shown must also be accepted by the host. A tool the host rejects is
// advertised but unusable, which is what shipped in 0.2.6. This drives the real tool list
// through the real decoder instead of reading source text.
func TestEveryPublishedBrowserToolDecodes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	serverT, clientT := sdk.NewInMemoryTransports()
	server, err := browser.NewMCPServer(noInvoker{}).Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	listed, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) < 20 {
		t.Fatalf("only %d tools published", len(listed.Tools))
	}
	for _, tool := range listed.Tools {
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("%s: unreadable schema: %v", tool.Name, err)
		}
		args := map[string]any{}
		for _, name := range schema.Required {
			args[name] = sampleArgument(name)
		}
		body, _ := json.Marshal(args)
		if _, err := decodeBrowserCall(browser.Call{Tool: tool.Name, Arguments: body}); err != nil {
			t.Errorf("%s is published to the model but the host rejects its own sample call %s: %v", tool.Name, body, err)
		}
	}
}
