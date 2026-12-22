package liveprovider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os/exec"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/provider"
)

// claudeSession keeps one Claude Code process open and sends each observation as a new user
// message with an image block.
type claudeSession struct {
	o      Options
	proc   *process
	parse  func([]byte) ([]provider.Event, provider.Result)
	turns  int
	cost   float64 // cumulative cost the CLI has reported for this process
	stale  bool    // an abandoned turn's output is still arriving
	warmed bool
}

// staleWait is how long an interrupted turn may take to finish before the process is
// restarted instead.
const staleWait = 2500 * time.Millisecond

func (c *claudeSession) Fresh() bool { return c.proc == nil || c.turns == 0 }

func (c *claudeSession) Reset() {
	if c.proc != nil {
		c.proc.close()
		c.proc = nil
	}
	c.turns, c.cost, c.stale = 0, 0, false
}

func (c *claudeSession) Close() error { c.Reset(); return nil }

func userMessage(t Turn) ([]byte, int, error) {
	content := []any{map[string]any{"type": "text", "text": t.Text}}
	size := len(t.Text)
	for _, img := range t.Images {
		data := base64.StdEncoding.EncodeToString(img.JPEG)
		size += len(data)
		content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/jpeg", "data": data}})
	}
	line, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	return line, size, err
}

// drain discards the rest of an abandoned turn.
func (c *claudeSession) drain(ctx context.Context) {
	timeout := time.NewTimer(staleWait)
	defer timeout.Stop()
	for c.stale {
		select {
		case line, ok := <-c.proc.lines:
			if !ok {
				c.Reset()
				return
			}
			events, _ := c.parse(line)
			for _, ev := range events {
				if ev.Kind == provider.EvDone {
					c.stale = false
				}
			}
		case <-timeout.C:
			c.Reset() // still generating: start over rather than wait
			return
		case <-ctx.Done():
			return
		}
	}
}

func (c *claudeSession) Turn(ctx context.Context, t Turn, calls chan<- Call) (Usage, error) {
	if c.stale && c.proc != nil {
		c.drain(ctx)
	}
	if err := ctx.Err(); err != nil {
		return Usage{}, err
	}
	if c.proc == nil {
		p, err := startProcess(func(life context.Context) (*exec.Cmd, func(), error) {
			return provider.ClaudeLiveCommand(life, c.o.Settings, c.o.System)
		})
		if err != nil {
			return Usage{}, err
		}
		c.proc, c.parse = p, provider.ClaudeLineParser()
	}
	line, size, err := userMessage(t)
	if err != nil {
		return Usage{}, err
	}
	if err := c.proc.write(line); err != nil {
		c.Reset()
		return Usage{}, err
	}
	c.turns++
	usage := Usage{BytesSent: size}
	var parser action.Stream
	streamed := false
	for {
		select {
		case <-ctx.Done():
			c.stale = true
			return usage, ctx.Err()
		case line, ok := <-c.proc.lines:
			if !ok {
				err := c.proc.lastError("Claude Code ended the session")
				c.Reset()
				return usage, err
			}
			events, result := c.parse(line)
			for _, ev := range events {
				switch ev.Kind {
				case provider.EvTextDelta:
					streamed = true
					emit(ctx, &parser, ev.Text, calls)
				case provider.EvText:
					if !streamed {
						emit(ctx, &parser, ev.Text, calls)
					}
				case provider.EvUsage:
					if u := ev.Usage; u != nil {
						usage.InputTokens, usage.OutputTokens, usage.CachedTokens = u.InputTokens, u.OutputTokens, u.CachedTokens
						usage.Reported = u.InputReported || u.OutputReported
						if u.CostReported { // the CLI reports a running total
							usage.CostUSD = max(0, u.CostUSD-c.cost)
							c.cost = max(c.cost, u.CostUSD)
						}
					}
				case provider.EvDone:
					if ev.IsError {
						c.Reset()
						return usage, errors.New("Claude: " + firstLine(result.Text))
					}
					return usage, nil
				}
			}
		}
	}
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' || i > 300 {
			return s[:i]
		}
	}
	return s
}
