package live

import (
	"context"
	"errors"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
	"phoenix/internal/telemetry"
)

const maxFailures = 3

// errEnd ends the session with a message.
type errEnd struct{ message string }

func (e errEnd) Error() string { return e.message }

// run is the session loop: wait until there is work, do one observe-decide-act cycle, and
// recover from what goes wrong.
func (c *Controller) run() {
	defer close(c.done)
	failures := 0
	var region *regionRequest
	defer func() {
		c.cfg.Computer.Halt()
		c.cfg.UI.ClearMarks()
		c.cfg.Model.Reset()
		_ = c.cfg.Model.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.status.State != Stopping {
			c.moveLocked(Stopping)
		}
		c.mem = memory{} // session data does not outlive the session
		c.moveForceLocked(Stopped)
	}()
	for {
		ctx, generation, ok := c.next()
		if !ok {
			return
		}
		out, err := c.cycle(ctx, generation, region)
		c.cfg.Computer.Release() // nothing stays held between turns
		c.mu.Lock()
		superseded := generation != c.generation || ctx.Err() != nil
		if c.work != nil && !superseded {
			c.work()
			c.work = nil
		}
		c.mu.Unlock()
		if c.life.Err() != nil {
			return
		}
		if superseded {
			region = nil
			continue // steered, paused or taken over
		}
		var end errEnd
		switch {
		case errors.As(err, &end), errors.Is(err, perception.ErrWindowGone):
			c.mu.Lock()
			c.status.Message = err.Error()
			c.moveLocked(Failed)
			c.mu.Unlock()
			c.note("problem", err.Error())
			return
		case err != nil:
			failures++
			c.cfg.Metrics.Add("errors", 1)
			c.note("problem", err.Error())
			c.cfg.Model.Reset()
			if failures >= maxFailures {
				c.hold(Paused, "Stopped trying after repeated errors: "+clip(err.Error(), 200)+" Resume to try again.")
				failures = 0
				continue
			}
			if !c.move(generation, Recovering) {
				continue
			}
			select {
			case <-time.After(c.cfg.RetryWait << (failures - 1)):
			case <-ctx.Done():
			case <-c.life.Done():
				return
			}
			c.move(generation, Observing)
			continue
		}
		failures = 0
		region = out.region
		if out.waitForUser != "" {
			c.hold(WaitingForUser, out.waitForUser)
			region = nil
		}
		if out.wait > 0 {
			c.await(generation, out.wait, out.since)
		}
	}
}

// next blocks until the session should work, and returns a context that the next user
// command cancels.
func (c *Controller) next() (context.Context, uint64, bool) {
	for {
		c.mu.Lock()
		if c.over() {
			c.mu.Unlock()
			return nil, 0, false
		}
		if !c.status.State.Holding() {
			if c.status.State != Observing {
				c.moveLocked(Observing)
			}
			c.cfg.Computer.Open()
			ctx, cancel := context.WithCancel(c.life)
			c.work = cancel
			generation := c.generation
			c.mu.Unlock()
			return ctx, generation, true
		}
		// A finished session must not go on watching the screen and holding the input.
		var expired <-chan time.Time
		if c.status.State == Completed {
			expired = time.After(c.cfg.DoneLinger)
		}
		c.mu.Unlock()
		select {
		case <-c.wake:
			c.restoreTarget()
		case <-expired:
			c.Stop()
		case <-c.life.Done():
			return nil, 0, false
		}
	}
}

// restoreTarget brings back the window being worked on: resuming usually happens from
// Phoenix's own panel, which now has the keyboard.
func (c *Controller) restoreTarget() {
	c.mu.Lock()
	target, holding, mode := c.lastTarget, c.status.State.Holding(), c.status.Mode
	c.mu.Unlock()
	if holding || target == 0 || mode == Guide {
		return
	}
	if w, ok := c.cfg.Computer.Window(c.cfg.Computer.Foreground()); ok && w.Own {
		_ = c.cfg.Computer.Focus(target)
	}
}

// await waits for the screen to change: the model asked to, or, in guide mode, it is the
// user's turn.
func (c *Controller) await(generation uint64, limit time.Duration, since uint64) {
	c.mu.Lock()
	ctx, cancel := context.WithCancel(c.life)
	defer cancel()
	stale := generation != c.generation || c.status.State.Holding() || c.over()
	if !stale {
		c.work = cancel
	}
	guide := c.status.Mode == Guide
	c.mu.Unlock()
	if stale {
		return
	}
	// Neither is a held state: the loop resumes by itself when the screen changes.
	c.mu.Lock()
	if guide {
		c.status.Message = "Your turn."
	}
	c.moveLocked(WaitingForApplication)
	c.mu.Unlock()
	_, _ = c.cfg.Screen.Settle(ctx, since, limit, 600*time.Millisecond, limit)
	c.mu.Lock()
	if guide && generation == c.generation {
		c.status.Message = ""
	}
	c.mu.Unlock()
}

type regionRequest struct{ x, y, w, h int }

// outcome is what one cycle asks of the loop.
type outcome struct {
	region      *regionRequest
	waitForUser string
	wait        time.Duration
	since       uint64
}

func (c *Controller) cycle(ctx context.Context, generation uint64, region *regionRequest) (outcome, error) {
	var out outcome
	c.mu.Lock()
	c.turns++
	turns, mode := c.turns, c.status.Mode
	steered := c.steered
	c.mu.Unlock()
	if turns > c.cfg.MaxTurns {
		out.waitForUser = "This is taking many steps. Check the result, then resume or give a new instruction."
		return out, nil
	}

	since := c.cfg.Screen.Version()
	frame, err := c.cfg.Screen.Snapshot(ctx)
	if err != nil {
		return out, err
	}
	since = max(since, frame.ID)
	started := time.Now()
	picture, err := perception.Render(frame, perception.RenderOptions{MaxEdge: c.cfg.MaxEdge, Quality: c.cfg.Quality, Cursor: true})
	if err != nil {
		return out, err
	}
	images := []liveprovider.Image{{JPEG: picture.JPEG, Label: "screen"}}
	if region != nil {
		r := picture.Transform.RectToDesktop(rect(region.x, region.y, region.w, region.h))
		if zoom, err := perception.Render(frame, perception.RenderOptions{Region: r, MaxEdge: c.cfg.MaxEdge, Quality: 82}); err == nil && !r.Empty() {
			images = append(images, liveprovider.Image{JPEG: zoom.JPEG, Label: "region"})
		}
	}
	c.cfg.Metrics.Observe(telemetry.Encode, time.Since(started))

	// A persistent conversation grows with every screenshot; restart it from the summary.
	if c.images >= c.cfg.ViewImages {
		c.cfg.Model.Reset()
	}
	if c.cfg.Model.Fresh() {
		c.images = 0
	}
	c.mu.Lock()
	text := c.mem.brief(briefing{mode: mode, scope: c.cfg.Scope, frame: frame, view: picture.Transform, fresh: c.cfg.Model.Fresh(), steered: steered, region: len(images) > 1, pid: c.cfg.ScopePID})
	c.steered = false
	if w, ok := frame.ForegroundWindow(); ok && !w.Own {
		c.status.App = w.App
	}
	c.mu.Unlock()
	if !c.move(generation, Thinking) {
		return out, context.Canceled
	}

	b := &batch{generation: generation, frame: frame, view: picture.Transform, focus: frame.Foreground, mode: mode}
	if s, ok := c.cfg.Model.(liveprovider.Streamer); ok {
		b.stream = s
	}
	turnCtx, endTurn := context.WithCancel(ctx)
	defer endTurn()
	calls := make(chan liveprovider.Call, 32) // bounded: a runaway model waits here
	type result struct {
		usage liveprovider.Usage
		err   error
	}
	done := make(chan result, 1)
	sent := time.Now()
	go func() {
		usage, err := c.cfg.Model.Turn(turnCtx, liveprovider.Turn{Text: text, Images: images}, calls)
		close(calls)
		done <- result{usage, err}
	}()
	if b.stream != nil {
		go c.feed(turnCtx, b.stream, frame.ID)
	}
	c.images++
	received := 0
	for call := range calls {
		if received == 0 {
			c.cfg.Metrics.Observe(telemetry.FirstAction, time.Since(sent))
		}
		received++
		reply := c.perform(ctx, b, call.Raw, &out)
		if call.Reply != nil {
			call.Reply(reply)
		}
		if received > 40 { // a turn is a short batch, not a script
			b.abort("too many actions in one turn")
			endTurn()
		}
	}
	res := <-done
	c.cfg.Metrics.Observe(telemetry.ModelTurn, time.Since(sent))
	c.account(res.usage)
	if res.err != nil && ctx.Err() == nil && turnCtx.Err() == nil {
		return out, res.err
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if b.completed != "" {
		c.complete(generation, b.completed)
		return out, nil
	}
	if out.waitForUser != "" {
		return out, nil
	}
	switch {
	case received == 0 || b.parsed == 0:
		b.idle = true
		c.mu.Lock()
		c.mem.add(generation, "your reply", "contained no valid action; answer with JSON action objects only")
		c.mu.Unlock()
		c.cfg.Metrics.Add("invalid_replies", 1)
	case b.inputs == 0 && b.marks > 0 && mode == Guide:
		out.wait, out.since = 45*time.Second, c.cfg.Screen.Version()
	case b.inputs == 0 && b.wait > 0:
		out.wait, out.since = b.wait, since
	}
	if b.inputs == 0 && b.marks == 0 && out.region == nil && c.cfg.Screen.Version() == frame.ID {
		c.mu.Lock()
		verdict := c.stall.Record("idle", false)
		c.mu.Unlock()
		if verdict == action.GiveUp {
			out.waitForUser = "Phoenix is not making progress. Say what to do differently, or finish this step yourself."
		} else if b.idle && out.wait == 0 {
			out.wait, out.since = 1500*time.Millisecond, frame.ID
		}
	}
	return out, nil
}

// feed streams fresh frames to a Level A model while it is working.
func (c *Controller) feed(ctx context.Context, s liveprovider.Streamer, sent uint64) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if c.cfg.Screen.Version() == sent {
			continue
		}
		frame, err := c.cfg.Screen.Snapshot(ctx)
		if err != nil {
			continue
		}
		picture, err := perception.Render(frame, perception.RenderOptions{MaxEdge: c.cfg.MaxEdge, Quality: c.cfg.Quality, Cursor: true})
		if err == nil && s.Stream(ctx, picture.JPEG) == nil {
			sent = frame.ID
			c.cfg.Metrics.Add("streamed_frames", 1)
		}
	}
}

func (c *Controller) account(u liveprovider.Usage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &c.status.Usage
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	t.CachedTokens += u.CachedTokens
	t.CostUSD += u.CostUSD
	t.BytesSent += u.BytesSent
	t.Reported = t.Reported || u.Reported
	c.status.Turns++
	c.cfg.Metrics.Add("bytes_sent", float64(u.BytesSent))
	c.cfg.Metrics.Add("turns", 1)
	c.publishLocked()
}

func (c *Controller) complete(generation uint64, evidence string) {
	c.cfg.Computer.Halt()
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation || c.over() || c.status.State.Holding() {
		return
	}
	c.mem.evidence = append(c.mem.evidence, clip(evidence, 200))
	if len(c.mem.evidence) > 5 {
		c.mem.evidence = c.mem.evidence[1:]
	}
	c.status.Message, c.status.Action = clip(evidence, 600), ""
	c.note("agent", "Done: "+evidence)
	c.moveLocked(Completed)
}
