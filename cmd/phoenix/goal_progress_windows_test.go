package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"phoenix/internal/library"
	"phoenix/internal/provider"
)

func TestGoalHTTPEmptySearchRejectsFalseCompletion(t *testing.T) {
	var rounds atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		delta := `{"content":"GOAL_EXHAUSTED: No eligible postings remain."}`
		switch rounds.Add(1) {
		case 1:
			delta = `{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"search","arguments":"{}"}}]}`
		case 2:
			delta = `{"content":"GOAL_DONE: No jobs found."}`
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s}]}\n\ndata: [DONE]\n\n", delta)
	}))
	defer server.Close()
	var driver provider.Provider
	for _, p := range provider.NewHTTPProviders() {
		if p.ID() == provider.Grok {
			driver = p
		}
	}
	if driver == nil {
		t.Fatal("missing HTTP driver")
	}
	calls := 0
	result, err := runGoalLoop(context.Background(), nil, "Find a job", func(ctx context.Context, h []provider.Message, p string, emit func(provider.Event)) (provider.Result, error) {
		return driver.Run(ctx, provider.Settings{Mode: provider.AuthAPIKey, APIKey: "fixture", BaseURL: server.URL + "/v1", Model: "grok-x"}, provider.Request{History: h, Prompt: p, Tools: []provider.Tool{{Name: "search", MCPName: "jobs_search", Server: "fixture", Parameters: json.RawMessage(`{"type":"object"}`)}}, ExecuteTool: func(context.Context, provider.ToolCall) (provider.ToolOutput, error) {
			calls++
			return provider.ToolOutput{Text: "[]"}, nil
		}}, emit)
	}, nil, nil)
	if err != nil || calls != 1 || rounds.Load() != 3 || !strings.HasPrefix(result.Text, "GOAL_EXHAUSTED:") {
		t.Fatalf("%v %+v calls=%d rounds=%d", err, result, calls, rounds.Load())
	}
}

func TestGoalBudgetAndAccounting(t *testing.T) {
	g := new(goalProgress)
	turns := 0
	result, err := g.run(context.Background(), nil, "research", func(_ context.Context, h []provider.Message, p string, emit func(provider.Event)) (provider.Result, error) {
		turns++
		if len(h) > 2 {
			t.Fatal("unbounded history")
		}
		g.offered([]provider.Tool{{Name: "search", Description: "abc"}})
		return provider.Result{Text: fmt.Sprint(turns), Usage: provider.Usage{InputTokens: 3, InputReported: true, OutputReported: turns != 2}}, nil
	}, nil, nil)
	if err != nil || turns != maxGoalTurns || !strings.HasPrefix(result.Text, "GOAL_EXHAUSTED:") || result.Usage.InputTokens != 3*turns || !result.Usage.InputReported || result.Usage.OutputReported || g.Steps[1].SchemaEstimate != 3 || g.Steps[1].HistoryEstimate == 0 {
		t.Fatal(result, err)
	}
}

func TestGoalRequiresFreshObservation(t *testing.T) {
	calls := 0
	g := new(goalProgress)
	result, err := g.run(context.Background(), nil, "Update form", func(_ context.Context, _ []provider.Message, _ string, emit func(provider.Event)) (provider.Result, error) {
		calls++
		tool := "browser_click"
		if calls > 1 {
			tool = "browser_snapshot"
		}
		emit(provider.Event{Kind: provider.EvToolResult, ToolName: tool, Text: "visible"})
		return provider.Result{Text: "GOAL_DONE: updated"}, nil
	}, nil, nil)
	if err != nil || calls != 2 || result.Text != "GOAL_DONE: updated" {
		t.Fatal(result, err)
	}
	data, err := json.Marshal(savedChat{Goal: g, Pending: &pendingChatRun{TaskID: "1"}})
	var restored savedChat
	if err != nil || json.Unmarshal(data, &restored) != nil || !strings.Contains(resumeGoal(&restored), "browser_click") || strings.Contains(string(data), "visible") {
		t.Fatal(string(data), err)
	}
}

func TestGoalPolicyAndEvidence(t *testing.T) {
	g := goalProgress{jobs: true}
	if include, _ := g.policy(library.ServerName, "tasks_delete"); include {
		t.Fatal("unrelated tool")
	}
	if _, approve := g.policy("external", "apply"); !approve {
		t.Fatal("missing approval")
	}
	if classifyAction("browser_click", provider.Event{IsError: true}).RetrySafe || !classifyAction("jobs_search", provider.Event{IsError: true}).RetrySafe {
		t.Fatal("retry policy")
	}
	g.findings(`FINDING: {"state":"actionable","source":"https://example.org/job","reason":"matches","evidence":"invented"}`, map[string]string{"https://example.org/job": "nothing"})
	if len(g.Findings) > 0 {
		t.Fatal("invented evidence")
	}
}
