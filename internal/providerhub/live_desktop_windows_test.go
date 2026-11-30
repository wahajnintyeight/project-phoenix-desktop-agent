//go:build windows

package providerhub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"phoenix/internal/desktop"
	"phoenix/internal/mcp"
	"phoenix/internal/provider"
)

type desktopProbeApprover struct {
	mu      sync.Mutex
	tools   map[string]int
	allowed map[string]bool
	app     string
}

type liveDesktopWindow struct {
	App   string `json:"app_name"`
	Title string `json:"title"`
	ID    string `json:"id"`
}

func liveDesktopWindows(ctx context.Context) ([]liveDesktopWindow, error) {
	env, err := desktop.NativeCLI().Run(ctx, false, "list-windows")
	if err != nil {
		return nil, err
	}
	if err := env.Err(); err != nil {
		return nil, err
	}
	var windows []liveDesktopWindow
	err = json.Unmarshal(env.Data, &windows)
	return windows, err
}

func TestLiveCodexScreenshotControl(t *testing.T) {
	if os.Getenv("PHOENIX_LIVE_DESKTOP_VISION_TEST") != "1" {
		t.Skip("set PHOENIX_LIVE_DESKTOP_VISION_TEST=1 to run a real Codex screenshot task")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	before, err := liveDesktopWindows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, len(before))
	for _, window := range before {
		seen[window.ID] = true
	}
	if err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "calc.exe")).Start(); err != nil {
		t.Fatal(err)
	}
	var target liveDesktopWindow
	for ctx.Err() == nil {
		windows, err := liveDesktopWindows(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, window := range windows {
			if !seen[window.ID] && strings.Contains(strings.ToLower(window.Title), "calculator") {
				target = window
				break
			}
		}
		if target.ID != "" {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if target.ID == "" {
		t.Fatal("a new Calculator window did not appear")
	}
	h, _, _, _ := newHub(t)
	defer h.Close()
	h.providers[provider.Codex] = provider.CodexProvider{}
	approver := &desktopProbeApprover{tools: make(map[string]int), allowed: map[string]bool{"desktop_screenshot": true, "desktop_click": true}, app: target.App}
	srv := mcp.Resolved{Server: mcp.Server{Name: desktop.ServerName, Transport: mcp.Stdio, Enabled: true}, InProcess: func() *sdk.Server {
		return desktop.NewServer(desktop.NativeCLI(), approver)
	}}
	req := provider.Request{
		System:     "Use only the available desktop tools and report what was actually observed.",
		Prompt:     fmt.Sprintf("In the newly opened Calculator window app=%s window_id=%s, use desktop_screenshot to see it and desktop_click with window-relative coordinates to click the digit 1. Then take another screenshot to verify. Use screenshots and coordinates only, not desktop_snapshot. Do not operate other windows.", target.App, target.ID),
		MCPServers: []mcp.Resolved{srv},
	}
	result, err := h.Run(ctx, provider.Codex, req, func(provider.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	approver.mu.Lock()
	if approver.tools["desktop_screenshot"] < 2 || approver.tools["desktop_click"] == 0 {
		t.Errorf("missing screenshot or click calls: %v; result=%s", approver.tools, result.Text)
	}
	approver.mu.Unlock()
	if result.IsError {
		t.Fatalf("agent reported an error: %s", result.Text)
	}
	env, err := desktop.NativeCLI().Run(ctx, false, "snapshot", "--app", target.App, "--window-id", target.ID)
	if err != nil || !strings.Contains(strings.ToLower(string(env.Data)), "display is 1") {
		t.Fatalf("Calculator did not show 1: err=%v snapshot=%s agent=%s", err, env.Data, result.Text)
	}
}

func (a *desktopProbeApprover) Approve(_ context.Context, req desktop.Request) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tools[req.Tool]++
	return a.allowed[req.Tool] && (a.app == "" || strings.EqualFold(a.app, req.App) || req.Tool == "desktop_set_value" && req.App == ""), nil
}

func TestLiveCodexAccessibilityControl(t *testing.T) {
	if os.Getenv("PHOENIX_LIVE_DESKTOP_ACCESSIBILITY_TEST") != "1" {
		t.Skip("set PHOENIX_LIVE_DESKTOP_ACCESSIBILITY_TEST=1 to edit a temporary file with Codex")
	}
	dir := t.TempDir()
	name := "phoenix-" + filepath.Base(filepath.Dir(dir)) + ".txt"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("initial content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "notepad.exe"), path).Start(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var target liveDesktopWindow
	for ctx.Err() == nil {
		windows, err := liveDesktopWindows(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, window := range windows {
			if strings.EqualFold(window.App, "notepad.exe") && strings.Contains(strings.ToLower(window.Title), strings.ToLower(strings.TrimSuffix(name, ".txt"))) {
				target = window
				break
			}
		}
		if target.ID != "" {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if target.ID == "" {
		t.Fatal("temporary Notepad window did not appear")
	}
	h, _, _, _ := newHub(t)
	defer h.Close()
	h.providers[provider.Codex] = provider.CodexProvider{}
	approver := &desktopProbeApprover{tools: make(map[string]int), allowed: map[string]bool{"desktop_snapshot": true, "desktop_set_value": true, "desktop_press": true}, app: target.App}
	srv := mcp.Resolved{Server: mcp.Server{Name: desktop.ServerName, Transport: mcp.Stdio, Enabled: true}, InProcess: func() *sdk.Server {
		return desktop.NewServer(desktop.NativeCLI(), approver)
	}}
	req := provider.Request{
		System:     "Use only the available desktop tools and report what was actually observed.",
		Prompt:     fmt.Sprintf("In Notepad app=%s window_id=%s, this window contains a temporary document with 'initial content'. Use desktop_snapshot and desktop_set_value on its editable control to replace it with exactly 'Phoenix accessibility verified'. Save with desktop_press ctrl+s targeting that same window. Do not operate other windows.", target.App, target.ID),
		MCPServers: []mcp.Resolved{srv},
	}
	result, err := h.Run(ctx, provider.Codex, req, func(provider.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	approver.mu.Lock()
	for _, tool := range []string{"desktop_snapshot", "desktop_set_value", "desktop_press"} {
		if approver.tools[tool] == 0 {
			t.Errorf("missing %s: %v; result=%s", tool, approver.tools, result.Text)
		}
	}
	approver.mu.Unlock()
	if result.IsError {
		t.Fatalf("agent reported an error: %s", result.Text)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(data)) != "Phoenix accessibility verified" {
		t.Fatalf("temporary file not saved correctly: %q, err=%v; agent=%s", data, err, result.Text)
	}
}

func TestLiveCodexLaunchesDesktopApp(t *testing.T) {
	if os.Getenv("PHOENIX_LIVE_DESKTOP_AGENT_TEST") != "1" {
		t.Skip("set PHOENIX_LIVE_DESKTOP_AGENT_TEST=1 to run a real Codex desktop task")
	}
	h, _, _, _ := newHub(t)
	defer h.Close()
	h.providers[provider.Codex] = provider.CodexProvider{}
	approver := &desktopProbeApprover{tools: make(map[string]int), allowed: map[string]bool{"desktop_apps": true, "desktop_launch": true, "desktop_windows": true}}
	srv := mcp.Resolved{
		Server: mcp.Server{Name: desktop.ServerName, Transport: mcp.Stdio, Enabled: true},
		InProcess: func() *sdk.Server {
			return desktop.NewServer(desktop.NativeCLI(), approver)
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req := provider.Request{
		System:     "Use only the available desktop tools, follow tool instructions, and report what was actually observed.",
		Prompt:     "Find the installed Windows Calculator application, open it, list open windows, and report whether Calculator is open. Do not click, type, read the clipboard, or operate any other app. You must use desktop_apps, desktop_launch, and desktop_windows.",
		MCPServers: []mcp.Resolved{srv},
	}
	result, err := h.Run(ctx, provider.Codex, req, func(provider.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	approver.mu.Lock()
	defer approver.mu.Unlock()
	for _, tool := range []string{"desktop_apps", "desktop_launch", "desktop_windows"} {
		if approver.tools[tool] == 0 {
			t.Errorf("agent did not call %s; calls=%v, result=%s", tool, approver.tools, result.Text)
		}
	}
	if result.IsError {
		t.Fatalf("agent reported an error: %s", result.Text)
	}
}
