package provider

// Long-lived CLI processes for live sessions. They use the same isolation and the same
// authentication environment as ordinary runs; the protocol is handled by the caller.

import (
	"context"
	"os/exec"
	"time"
)

func liveCommand(ctx context.Context, env []string, path string, args []string) (*exec.Cmd, func(), error) {
	dir, cleanup, err := workDir("")
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env, cmd.Dir = env, dir
	hideWindow(cmd)
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 3 * time.Second
	return cmd, cleanup, nil
}

// ClaudeLiveCommand is Claude Code reading a stream of user messages on stdin and answering
// each in the same conversation: no built-in tools, hooks, settings or MCP servers.
func ClaudeLiveCommand(ctx context.Context, s Settings, system string) (*exec.Cmd, func(), error) {
	path, ok := claudePath(s)
	if !ok {
		return nil, nil, ErrNotInstalled
	}
	if s.Mode == AuthAPIKey && s.APIKey == "" {
		return nil, nil, ErrNotReady
	}
	if err := checkModelArgs(s, Request{}); err != nil {
		return nil, nil, err
	}
	args := claudeArgs(s, Request{})
	args = append(args, "--input-format", "stream-json", "--system-prompt", system)
	return liveCommand(ctx, claudeEnv(s), path, args)
}

// ClaudeLineParser turns one CLI session's output lines into events. EvDone ends each turn.
func ClaudeLineParser() func([]byte) ([]Event, Result) {
	p := &claudeParser{}
	return func(line []byte) ([]Event, Result) {
		events := p.Parse(line)
		return events, p.result
	}
}

// CodexLiveCommand is `codex app-server`: a persistent JSON-RPC session over stdio, with the
// built-in shell, browser and computer tools switched off and no user MCP servers.
func CodexLiveCommand(ctx context.Context, s Settings) (*exec.Cmd, func(), error) {
	path, ok := codexPath(s)
	if !ok {
		return nil, nil, ErrNotInstalled
	}
	if s.Mode == AuthAPIKey && s.APIKey == "" {
		return nil, nil, ErrNotReady
	}
	if err := checkModelArgs(s, Request{}); err != nil {
		return nil, nil, err
	}
	args := []string{"app-server", "-c", "mcp_servers={}"}
	for _, f := range codexLean(ctx, path) {
		args = append(args, "--disable", f)
	}
	return liveCommand(ctx, codexEnv(s), path, args)
}

// KillProcessTree ends a live command and everything it started.
func KillProcessTree(cmd *exec.Cmd) { _ = killTree(cmd) }
