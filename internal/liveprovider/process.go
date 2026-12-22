package liveprovider

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"

	"phoenix/internal/provider"
)

// process is a running CLI that speaks lines of JSON on stdin and stdout.
type process struct {
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	cleanup func()
	lines   chan []byte // closed when the process ends

	writeMu sync.Mutex
	stdin   io.WriteCloser

	errMu sync.Mutex
	errs  string
}

type tailWriter struct{ p *process }

func (t tailWriter) Write(b []byte) (int, error) {
	t.p.errMu.Lock()
	defer t.p.errMu.Unlock()
	t.p.errs += string(b)
	if len(t.p.errs) > 2048 {
		t.p.errs = t.p.errs[len(t.p.errs)-2048:]
	}
	return len(b), nil
}

func (p *process) lastError(fallback string) error {
	p.errMu.Lock()
	defer p.errMu.Unlock()
	lines := strings.Split(strings.TrimSpace(p.errs), "\n")
	if msg := strings.TrimSpace(lines[len(lines)-1]); msg != "" {
		return errors.New(fallback + ": " + msg)
	}
	return errors.New(fallback)
}

// startProcess runs a command built by build. The process lives until close, independent of
// any one turn's context.
func startProcess(build func(context.Context) (*exec.Cmd, func(), error)) (*process, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd, cleanup, err := build(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	p := &process{cmd: cmd, cancel: cancel, cleanup: cleanup, lines: make(chan []byte, 64)}
	cmd.Stderr = tailWriter{p}
	stdin, err := cmd.StdinPipe()
	if err == nil {
		p.stdin = stdin
		var stdout io.ReadCloser
		if stdout, err = cmd.StdoutPipe(); err == nil {
			if err = cmd.Start(); err == nil {
				go p.read(ctx, stdout)
				return p, nil
			}
		}
	}
	cancel()
	cleanup()
	return nil, err
}

func (p *process) read(ctx context.Context, stdout io.Reader) {
	defer close(p.lines)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		select {
		case p.lines <- append([]byte(nil), line...):
		case <-ctx.Done():
			return
		}
	}
}

func (p *process) write(line []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if _, err := p.stdin.Write(append(line, '\n')); err != nil {
		return p.lastError("the model process stopped")
	}
	return nil
}

func (p *process) close() {
	_ = p.stdin.Close()
	provider.KillProcessTree(p.cmd)
	p.cancel()
	for range p.lines { // let the reader finish
	}
	_ = p.cmd.Wait()
	p.cleanup()
}
