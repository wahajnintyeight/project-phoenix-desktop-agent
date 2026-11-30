//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"phoenix/internal/desktop"
	"phoenix/internal/mcp"
	"phoenix/internal/provider"
	"phoenix/internal/providerhub"
	"phoenix/internal/secrets"
)

func TestLiveChatDesktopServer(t *testing.T) {
	if os.Getenv("PHOENIX_LIVE_CHAT_DESKTOP_TEST") != "1" {
		t.Skip("set PHOENIX_LIVE_CHAT_DESKTOP_TEST=1 to run a real Codex desktop task")
	}
	dir := t.TempDir()
	vault, err := secrets.Open(filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := providerhub.New(filepath.Join(dir, "config.yaml"), vault, provider.CodexProvider{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	broker := desktop.NewBroker(func(desktop.Pending) {})
	run, err := broker.NewAutomaticRun(ctx)
	if err != nil {
		t.Fatal(err)
	}
	server, err := desktopServer(run)
	if err != nil {
		t.Fatal(err)
	}
	var events strings.Builder
	result, err := h.Run(ctx, provider.Codex, provider.Request{
		System:     "Use only the desktop tools for this task." + chatDesktop,
		Prompt:     "Find and open the installed Calculator app, then list windows and report whether it opened. Do not click or type in any app. Use desktop_apps, desktop_launch, and desktop_windows.",
		MCPServers: []mcp.Resolved{server},
	}, func(event provider.Event) {
		if event.Kind == provider.EvToolUse {
			events.Write(event.ToolInput)
		}
	})
	if err != nil || result.IsError {
		t.Fatalf("agent failed: result=%s err=%v", result.Text, err)
	}
	for _, tool := range []string{"desktop_apps", "desktop_launch", "desktop_windows"} {
		if !strings.Contains(events.String(), tool) {
			t.Errorf("agent did not call %s: %s", tool, events.String())
		}
	}
}
