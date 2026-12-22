package liveprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/provider"
)

// codexSession drives `codex app-server`: one thread, one turn per observation.
type codexSession struct {
	o      Options
	proc   *process
	thread string
	nextID int
	turns  int
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *codexSession) Fresh() bool { return c.proc == nil || c.turns == 0 }

func (c *codexSession) Reset() {
	if c.proc != nil {
		c.proc.close()
		c.proc = nil
	}
	c.thread, c.turns, c.nextID = "", 0, 0
}

func (c *codexSession) Close() error { c.Reset(); return nil }

func (c *codexSession) send(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.proc.write(line)
}

func (c *codexSession) request(method string, params any) (int, error) {
	c.nextID++
	return c.nextID, c.send(map[string]any{"id": c.nextID, "method": method, "params": params})
}

// receive reads one message, answering any request from the server with a refusal: a live
// session grants Codex no commands, files or tools of its own.
func (c *codexSession) receive(ctx context.Context) (rpcMessage, error) {
	for {
		select {
		case <-ctx.Done():
			return rpcMessage{}, ctx.Err()
		case line, ok := <-c.proc.lines:
			if !ok {
				return rpcMessage{}, c.proc.lastError("Codex ended the session")
			}
			var m rpcMessage
			if json.Unmarshal(line, &m) != nil {
				continue
			}
			if m.Method != "" && len(m.ID) > 0 {
				_ = c.send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "not available in this session"}})
				continue
			}
			return m, nil
		}
	}
}

func (c *codexSession) await(ctx context.Context, id int) (json.RawMessage, error) {
	want := fmt.Sprint(id)
	for {
		m, err := c.receive(ctx)
		if err != nil {
			return nil, err
		}
		if string(m.ID) == want && m.Method == "" {
			if m.Error != nil {
				return nil, errors.New("Codex: " + firstLine(m.Error.Message))
			}
			return m.Result, nil
		}
	}
}

func (c *codexSession) start(ctx context.Context) error {
	p, err := startProcess(func(life context.Context) (*exec.Cmd, func(), error) {
		return provider.CodexLiveCommand(life, c.o.Settings)
	})
	if err != nil {
		return err
	}
	c.proc = p
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	id, err := c.request("initialize", map[string]any{"clientInfo": map[string]any{"name": "phoenix_live", "title": "Phoenix Live", "version": "1"}})
	if err != nil {
		return err
	}
	if _, err = c.await(ctx, id); err != nil {
		return err
	}
	if err = c.send(map[string]any{"method": "initialized"}); err != nil {
		return err
	}
	params := map[string]any{
		"approvalPolicy": "never", "sandbox": "read-only", "ephemeral": true,
		"cwd": p.cmd.Dir, "baseInstructions": c.o.System,
	}
	if c.o.Settings.Model != "" {
		params["model"] = c.o.Settings.Model
	}
	if id, err = c.request("thread/start", params); err != nil {
		return err
	}
	raw, err := c.await(ctx, id)
	if err != nil {
		return err
	}
	var out struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Thread.ID == "" {
		return errors.New("Codex did not start a thread")
	}
	c.thread = out.Thread.ID
	return nil
}

func (c *codexSession) Turn(ctx context.Context, t Turn, calls chan<- Call) (Usage, error) {
	if c.proc == nil {
		if err := c.start(ctx); err != nil {
			c.Reset()
			return Usage{}, err
		}
	}
	input := []any{map[string]any{"type": "text", "text": t.Text, "text_elements": []any{}}}
	usage := Usage{BytesSent: len(t.Text)}
	for _, img := range t.Images {
		url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img.JPEG)
		usage.BytesSent += len(url)
		input = append(input, map[string]any{"type": "image", "url": url})
	}
	params := map[string]any{"threadId": c.thread, "input": input}
	if c.o.Settings.Effort != "" {
		params["effort"] = c.o.Settings.Effort
	}
	id, err := c.request("turn/start", params)
	if err != nil {
		c.Reset()
		return usage, err
	}
	c.turns++
	var parser action.Stream
	turnID := ""
	for {
		m, err := c.receive(ctx)
		if err != nil {
			if ctx.Err() != nil && turnID != "" {
				// Ask Codex to stop generating; the thread stays usable.
				_, _ = c.request("turn/interrupt", map[string]any{"threadId": c.thread, "turnId": turnID})
				return usage, ctx.Err()
			}
			c.Reset()
			return usage, err
		}
		var p struct {
			Delta  string `json:"delta"`
			TurnID string `json:"turnId"`
			Turn   struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
			TokenUsage struct {
				Last struct {
					InputTokens  int `json:"inputTokens"`
					CachedTokens int `json:"cachedInputTokens"`
					OutputTokens int `json:"outputTokens"`
				} `json:"last"`
			} `json:"tokenUsage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			WillRetry bool `json:"willRetry"`
		}
		_ = json.Unmarshal(m.Params, &p)
		switch {
		case m.Method == "" && string(m.ID) == fmt.Sprint(id):
			if m.Error != nil {
				c.Reset()
				return usage, errors.New("Codex: " + firstLine(m.Error.Message))
			}
			var r struct {
				Turn struct {
					ID string `json:"id"`
				} `json:"turn"`
			}
			_ = json.Unmarshal(m.Result, &r)
			turnID = r.Turn.ID
		case m.Method == "item/agentMessage/delta" && (p.TurnID == turnID || turnID == ""):
			emit(ctx, &parser, p.Delta, calls)
		case m.Method == "thread/tokenUsage/updated" && (p.TurnID == turnID || turnID == ""):
			last := p.TokenUsage.Last
			usage.InputTokens, usage.OutputTokens, usage.CachedTokens, usage.Reported = last.InputTokens, last.OutputTokens, last.CachedTokens, true
		case m.Method == "turn/completed" && p.Turn.ID == turnID:
			if p.Turn.Status == "failed" {
				msg := "the turn failed"
				if p.Turn.Error != nil {
					msg = p.Turn.Error.Message
				}
				c.Reset()
				return usage, errors.New("Codex: " + firstLine(msg))
			}
			return usage, nil
		case m.Method == "error" && !p.WillRetry && p.Error.Message != "":
			c.Reset()
			return usage, errors.New("Codex: " + firstLine(p.Error.Message))
		}
	}
}
