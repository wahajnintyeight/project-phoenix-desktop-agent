package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Pool keeps the user's MCP servers connected for the life of the app. Starting a server (an
// npx download, a Python venv, a TLS handshake) and listing its tools is slow, so it is done
// once at launch, not once per chat message: a run takes the already-open session and its
// cached tool list. A web server that drops is reconnected straight away (a local one on next
// use), and one that failed recently is skipped for a short while so a broken entry cannot
// stall every message.
type Pool struct {
	// Trace, when set, receives one line per connect with its duration (never a secret).
	Trace func(format string, args ...any)

	mu      sync.Mutex
	entries map[string]*poolEntry
	good    map[string]string // name -> fingerprint of servers that have connected before
	closed  bool
}

type poolEntry struct {
	fp      string // fingerprint of the resolved config; a change means reconnect
	ready   chan struct{}
	session *sdk.ClientSession
	cleanup func()
	tools   []poolTool
	err     error
	failed  time.Time
	stale   bool // the server said its tool list changed
	ctx     context.Context
	cancel  context.CancelFunc // ends a connect that is still retrying
	delays  []time.Duration    // pauses between attempts after a transient failure
}

type poolTool struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

const (
	connectTimeout = 90 * time.Second // generous: the first npx run may download a package
	retryAfter     = 20 * time.Second // do not hammer a server that just failed
)

// Retry schedule for web servers, as Claude Code does it: three more tries for a first connect,
// five with doubling pauses after a drop.
var (
	connectDelays   = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	reconnectDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	// knownWait is how long a run waits for a server that has worked before: running without
	// a tool the chat already relies on is worse than a slower reply.
	knownWait = 15 * time.Second
	// stableAfter keeps a server that accepts and drops at once from being redialled forever.
	stableAfter = 10 * time.Second
)

// NewPool returns an empty pool.
func NewPool() *Pool { return &Pool{entries: map[string]*poolEntry{}, good: map[string]string{}} }

// fingerprint changes whenever anything that affects the connection changes, including secret
// values (hashed, so the value itself is never kept as a key).
func fingerprint(s Resolved) string {
	h := sha256.New()
	enc := func(parts ...string) {
		for _, p := range parts {
			fmt.Fprintf(h, "%d:%s|", len(p), p)
		}
	}
	enc(string(s.Transport), s.Command, strings.Join(s.Args, "\x00"), s.URL, s.OAuthRef)
	for _, m := range []map[string]string{s.EnvValues, s.HeaderValues} {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			enc(k, m[k])
		}
		enc("--")
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// Warm starts connecting to the servers in the background and returns at once.
func (p *Pool) Warm(servers []Resolved) {
	for _, s := range servers {
		s := s
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
			defer cancel()
			_, _ = p.acquire(ctx, s)
		}()
	}
}

// WarmAndWait connects the servers in parallel and returns how many connected, once each has
// connected or failed (or ctx ends).
func (p *Pool) WarmAndWait(ctx context.Context, servers []Resolved) int {
	var wg sync.WaitGroup
	var ok atomic.Int32
	for _, s := range servers {
		wg.Add(1)
		go func(s Resolved) {
			defer wg.Done()
			if _, err := p.acquire(ctx, s); err == nil {
				ok.Add(1)
			}
		}(s)
	}
	wg.Wait()
	return int(ok.Load())
}

// Sync closes sessions for servers that are no longer wanted (removed, disabled or edited).
func (p *Pool) Sync(servers []Resolved) {
	want := map[string]string{}
	for _, s := range servers {
		want[s.Name] = fingerprint(s)
	}
	p.mu.Lock()
	var drop []*poolEntry
	for name, e := range p.entries {
		if fp, ok := want[name]; !ok || fp != e.fp {
			drop = append(drop, e)
			delete(p.entries, name)
		}
	}
	p.mu.Unlock()
	for _, e := range drop {
		e.close()
	}
}

// Close disconnects everything (app exit). Stdio servers are stopped.
func (p *Pool) Close() {
	p.mu.Lock()
	p.closed = true
	all := p.entries
	p.entries = map[string]*poolEntry{}
	p.mu.Unlock()
	for _, e := range all {
		e.close()
	}
}

func (e *poolEntry) close() {
	e.cancel()
	<-e.ready
	if e.session != nil {
		_ = e.session.Close()
	}
	if e.cleanup != nil {
		e.cleanup()
	}
}

// acquire returns a connected entry, connecting if needed. The connection is made with its own
// context so a canceled chat run does not abort a start-up that later runs will want.
func (p *Pool) acquire(ctx context.Context, s Resolved) (*poolEntry, error) {
	fp := fingerprint(s)
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("MCP pool is closed")
	}
	e := p.entries[s.Name]
	if e != nil && e.fp != fp {
		delete(p.entries, s.Name)
		old := e
		e = nil
		go old.close()
	}
	if e != nil {
		select {
		case <-e.ready:
			if e.err != nil && time.Since(e.failed) > retryAfter {
				delete(p.entries, s.Name)
				e = nil
			}
		default:
		}
	}
	if e == nil {
		e = p.startLocked(s, fp, connectDelays)
	}
	p.mu.Unlock()

	select {
	case <-e.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e.err != nil {
		return nil, e.err
	}
	if e.stale {
		if err := p.relist(ctx, e, s); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// startLocked registers a new entry and connects it in the background. p.mu is held.
func (p *Pool) startLocked(s Resolved, fp string, delays []time.Duration) *poolEntry {
	e := &poolEntry{fp: fp, ready: make(chan struct{}), delays: delays}
	e.ctx, e.cancel = context.WithTimeout(context.Background(), connectTimeout)
	p.entries[s.Name] = e
	go p.connect(e, s)
	return e
}

func (p *Pool) connect(e *poolEntry, s Resolved) {
	started := time.Now()
	defer close(e.ready)
	defer e.cancel()
	var (
		session *sdk.ClientSession
		cleanup func()
		tools   []poolTool
		err     error
	)
	for attempt := 0; ; attempt++ {
		session, cleanup, err = connectSession(e.ctx, s, func() { e.stale = true })
		if err == nil {
			if tools, err = listTools(e.ctx, session, s); err != nil {
				_ = session.Close()
				cleanup()
			}
		}
		if err == nil || s.Transport != HTTP || attempt >= len(e.delays) || !transient(err) {
			break
		}
		p.trace("mcp pool: %s attempt %d failed, retrying: %v", s.Name, attempt+1, scrub(err, s))
		select {
		case <-time.After(e.delays[attempt]):
		case <-e.ctx.Done():
		}
		if e.ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		e.err, e.failed = scrub(err, s), time.Now()
		p.trace("mcp pool: %s unavailable after %dms: %v", s.Name, time.Since(started).Milliseconds(), e.err)
		return
	}
	e.session, e.cleanup, e.tools = session, cleanup, tools
	p.mu.Lock()
	p.good[s.Name] = e.fp
	p.mu.Unlock()
	p.trace("mcp pool: %s connected in %dms (%d tools)", s.Name, time.Since(started).Milliseconds(), len(tools))
	up := time.Now()
	// If the server goes away (crash, update, network), forget it. A web server is redialled at
	// once so the next message does not pay for it; a local program is restarted on next use.
	go func() {
		err := session.Wait()
		p.mu.Lock()
		// Sync, Close and reopen unregister first, so only an unexpected drop finds itself here.
		if p.entries[s.Name] == e {
			delete(p.entries, s.Name)
			if s.Transport == HTTP && !p.closed && time.Since(up) >= stableAfter {
				p.startLocked(s, e.fp, reconnectDelays)
			}
		}
		p.mu.Unlock()
		if err != nil {
			err = scrub(err, s)
		}
		p.trace("mcp pool: %s disconnected after %s: %v", s.Name, time.Since(up).Round(time.Second), err)
	}()
}

func (p *Pool) trace(format string, args ...any) {
	if p.Trace != nil {
		p.Trace(format, args...)
	}
}

// transient says whether trying again could help. Sign-in and "not found" answers will not
// change by themselves (and retrying a sign-in could open the browser again).
func transient(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	text := err.Error()
	for _, s := range []string{"Internal Server Error", "Bad Gateway", "Service Unavailable", "Gateway Timeout", "Too Many Requests", "connection refused", "connection reset"} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// reopen replaces a session the server no longer knows and returns the new one.
func (p *Pool) reopen(ctx context.Context, s Resolved, old *sdk.ClientSession) (*sdk.ClientSession, error) {
	p.mu.Lock()
	if e := p.entries[s.Name]; e != nil {
		select {
		case <-e.ready:
			if e.session == old {
				delete(p.entries, s.Name)
				go e.close()
			}
		default:
		}
	}
	p.mu.Unlock()
	e, err := p.acquire(ctx, s)
	if err != nil {
		return nil, err
	}
	return e.session, nil
}

// knows says whether this exact server has connected since launch.
func (p *Pool) knows(s Resolved) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.good[s.Name] == fingerprint(s)
}

func (p *Pool) relist(ctx context.Context, e *poolEntry, s Resolved) error {
	tools, err := listTools(ctx, e.session, s)
	if err != nil {
		return err
	}
	p.mu.Lock()
	e.tools, e.stale = tools, false
	p.mu.Unlock()
	return nil
}

func listTools(ctx context.Context, session *sdk.ClientSession, s Resolved) ([]poolTool, error) {
	var out []poolTool
	total := 0
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("could not list tools: %w", err)
		}
		if len(out) >= maxRuntimeTools {
			return nil, fmt.Errorf("the server offers more than %d tools", maxRuntimeTools)
		}
		schema, err := inputSchema(tool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", tool.Name, err)
		}
		total += len(schema)
		if total > maxToolSchemasTotal {
			return nil, errors.New("the tool schemas are too large")
		}
		out = append(out, poolTool{
			Name:        tool.Name,
			Description: clip(redactValues(tool.Description, s), 800),
			Schema:      json.RawMessage(redactValues(string(schema), s)),
		})
	}
	return out, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// aliasName builds the name the model sees: the server and tool, so the name itself says what
// the tool is for (a bare "mcp_tool_017" tells the model nothing). It stays within the 64
// characters providers allow and is unique within the run.
func aliasName(server, tool string, bare bool, used map[string]bool) string {
	base := server + "_" + tool
	if bare { // Phoenix's own tools are already namespaced (browser_click, files_list)
		base = tool
	}
	base = unsafeName.ReplaceAllString(base, "_")
	if len(base) > 56 {
		base = base[:56]
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s_%d", base, i)
	}
	used[name] = true
	return name
}

// OpenAvailable assembles one run's tool set, waiting as long as the servers need to connect.
func (p *Pool) OpenAvailable(ctx context.Context, pooled, ephemeral []Resolved) (*Runtime, []string, error) {
	rt, unavailable, starting, err := p.OpenRun(ctx, pooled, ephemeral, 0)
	return rt, append(unavailable, starting...), err
}

// OpenRun assembles one run's tool set. Pooled servers come from their open sessions;
// ephemeral ones (Phoenix's own per-run tools, tied to this run's approvals) are opened now and
// closed with the runtime. Pooled sessions are never closed by Runtime.Close.
//
// wait bounds how long the run waits for pooled servers that are still connecting (0 waits for
// them all); one that has worked before gets up to knownWait. A message should never sit behind a slow npx download: servers that are not ready
// in time are returned as starting, the run goes ahead without them, and their connection
// carries on in the background for the next message. unavailable lists servers that failed.
func (p *Pool) OpenRun(ctx context.Context, pooled, ephemeral []Resolved, wait time.Duration) (rt *Runtime, unavailable, starting []string, err error) {
	r := &Runtime{targets: map[string]target{}}
	used := map[string]bool{}
	total := 0
	add := func(server Resolved, session *sdk.ClientSession, tools []poolTool, bare bool) bool {
		bytes := 0
		for _, t := range tools {
			bytes += len(t.Schema)
		}
		if len(r.functions)+len(tools) > maxRuntimeTools || total+bytes > maxToolSchemasTotal {
			return false
		}
		total += bytes
		for _, t := range tools {
			name := aliasName(server.Name, t.Name, bare, used)
			r.functions = append(r.functions, Function{
				Name: name, Server: server.Name, MCPName: t.Name,
				Description: clip("MCP server "+server.Name+" tool "+t.Name+": "+t.Description, 800),
				Parameters:  t.Schema, RequireApproval: server.RequireApproval,
			})
			r.targets[name] = target{server: server, session: session, tool: t.Name}
		}
		return true
	}

	// Pooled servers connect in parallel; a cold one costs its own start-up, not the sum.
	type result struct {
		i   int
		e   *poolEntry
		err error
	}
	done := make(chan result, len(pooled))
	for i, s := range pooled {
		go func(i int, s Resolved) {
			e, err := p.acquire(ctx, s)
			done <- result{i, e, err}
		}(i, s)
	}
	// Phoenix's own tools open while the pooled servers connect, and are registered first so
	// they keep their plain names.
	for _, s := range ephemeral {
		one, err := Open(ctx, []Resolved{s})
		if err != nil {
			unavailable = append(unavailable, s.Name)
			continue
		}
		var tools []poolTool
		for _, fn := range one.functions {
			tools = append(tools, poolTool{Name: fn.MCPName, Description: strings.TrimPrefix(fn.Description, "MCP server "+s.Name+" tool "+fn.MCPName+": "), Schema: fn.Parameters})
		}
		if !add(s, one.sessions[0], tools, true) {
			one.Close()
			unavailable = append(unavailable, s.Name)
			continue
		}
		r.sessions = append(r.sessions, one.sessions...)
		r.cleanups = append(r.cleanups, one.cleanups...)
	}

	results := make([]*result, len(pooled))
	var timeout <-chan time.Time
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		timeout = t.C
	}
	extended := false
collect:
	for got := 0; got < len(pooled); {
		select {
		case res := <-done:
			results[res.i] = &res
			got++
		case <-timeout:
			if !extended && knownWait > wait {
				for i, s := range pooled {
					extended = extended || results[i] == nil && p.knows(s)
				}
				if extended {
					timeout = time.After(knownWait - wait)
					continue
				}
			}
			break collect
		case <-ctx.Done():
			r.Close()
			return nil, nil, nil, ctx.Err()
		}
	}
	for i, s := range pooled {
		switch res := results[i]; {
		case res == nil:
			starting = append(starting, s.Name)
		case res.err != nil || !add(s, res.e.session, res.e.tools, false):
			unavailable = append(unavailable, s.Name)
		default:
			reopen := func(ctx context.Context, old *sdk.ClientSession) (*sdk.ClientSession, error) {
				return p.reopen(ctx, s, old)
			}
			for name, t := range r.targets {
				if t.session == res.e.session {
					t.reopen = reopen
					r.targets[name] = t
				}
			}
		}
	}
	return r, unavailable, starting, nil
}
