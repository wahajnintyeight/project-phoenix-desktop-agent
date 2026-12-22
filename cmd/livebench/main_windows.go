// Command livebench measures Phoenix Live's local pipeline on this computer: capture, change
// detection, encoding, input dispatch, stopping, and a capture soak. It reads the primary
// monitor into memory, writes no pictures and sends nothing anywhere. It does not press any
// key or button; the input test moves the pointer to where it already is.
//
// usage: go run ./cmd/livebench [-n 200] [-soak 60s]
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"runtime"
	"sync/atomic"
	"time"

	"phoenix/internal/control"
	"phoenix/internal/desktop"
	"phoenix/internal/perception"
	"phoenix/internal/telemetry"
)

func row(name string, samples []float64, extra string) {
	l := telemetry.Summarise(samples, len(samples))
	fmt.Printf("%-34s n=%-5d p50 %8.3f  p95 %8.3f  p99 %8.3f ms  %s\n", name, l.Count, l.P50, l.P95, l.P99, extra)
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// capture times n captures that returned new pixels, and counts those that had nothing new.
func capture(c perception.Capturer, n int) (times []float64, unchanged int, last perception.Raw) {
	defer c.Close()
	var raw perception.Raw
	deadline := time.Now().Add(20 * time.Second)
	for len(times) < n && time.Now().Before(deadline) {
		started := time.Now()
		changed, err := c.Capture(context.Background(), &raw)
		cost := time.Since(started)
		switch {
		case err != nil:
			fmt.Printf("%s: %v\n", c.Name(), err)
			return times, unchanged, last
		case !changed:
			unchanged++
			time.Sleep(5 * time.Millisecond)
		default:
			times = append(times, ms(cost))
			last = raw
		}
	}
	return times, unchanged, last
}

type desk struct{}

func (desk) Foreground() uintptr          { return desktop.Foreground() }
func (desk) Cursor() image.Point          { return desktop.CursorPos() }
func (desk) Windows() []perception.Window { return nil }

func main() {
	n := flag.Int("n", 200, "samples per measurement")
	soak := flag.Duration("soak", time.Minute, "how long to run continuous capture")
	flag.Parse()
	perception.EnsureDPIAware()
	displays := perception.Displays()
	if len(displays) == 0 {
		fmt.Println("no display")
		return
	}
	primary := displays[0]
	area := func() image.Rectangle { return primary.Bounds }
	fmt.Printf("primary display %dx%d at %d DPI, %d display(s), %d logical processors\n\n",
		primary.Bounds.Dx(), primary.Bounds.Dy(), primary.DPI, len(displays), runtime.NumCPU())

	gdi, _, frame := capture(perception.NewScreenCapturer(area), *n)
	row("capture, GDI", gdi, "")
	if d, err := perception.NewDXGICapturer(area); err != nil {
		fmt.Println("desktop duplication unavailable:", err)
	} else {
		times, unchanged, _ := capture(d, min(*n, 100))
		row("capture, desktop duplication", times, fmt.Sprintf("(%d polls found nothing new)", unchanged))
	}
	if len(frame.Pix) == 0 {
		return
	}

	w, h := primary.Bounds.Dx(), primary.Bounds.Dy()
	other := append([]byte(nil), frame.Pix...)
	for i := 0; i < len(other); i += 4 * 4096 {
		other[i] ^= 0xff
	}
	var same, different []float64
	for range *n {
		started := time.Now()
		perception.Diff(frame.Pix, frame.Pix, w, h)
		same = append(same, ms(time.Since(started)))
		started = time.Now()
		perception.Diff(frame.Pix, other, w, h)
		different = append(different, ms(time.Since(started)))
	}
	row("change detection, unchanged", same, "")
	row("change detection, scattered", different, "")

	f := &perception.Frame{Bounds: primary.Bounds, Pix: frame.Pix}
	for _, q := range []struct {
		name          string
		edge, quality int
	}{{"low 1024 q60", 1024, 60}, {"balanced 1280 q70", 1280, 70}, {"high 1600 q80", 1600, 80}} {
		var times []float64
		size := 0
		for range min(*n, 60) {
			started := time.Now()
			p, err := perception.Render(f, perception.RenderOptions{MaxEdge: q.edge, Quality: q.quality})
			if err != nil {
				fmt.Println(err)
				return
			}
			times = append(times, ms(time.Since(started)))
			size = len(p.JPEG)
		}
		row("downscale and JPEG, "+q.name, times, fmt.Sprintf("(%d KB)", size/1024))
	}

	// Input dispatch through the latch, without visibly moving anything.
	gate := control.NewGate(desktop.Injector{}, desktop.CursorPos)
	gate.Open()
	var moves []float64
	for range *n {
		at := desktop.CursorPos()
		started := time.Now()
		if err := gate.Move(at); err != nil {
			fmt.Println("input:", err)
			break
		}
		moves = append(moves, ms(time.Since(started)))
		time.Sleep(2 * time.Millisecond)
	}
	row("input dispatch (SendInput)", moves, "")

	// Stop while another goroutine keeps injecting: how long until input is refused.
	var stops []float64
	for range min(*n, 100) {
		gate.Open()
		var refused atomic.Int64
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				if err := gate.Move(desktop.CursorPos()); err != nil {
					refused.Store(time.Now().UnixNano())
					return
				}
			}
		}()
		time.Sleep(3 * time.Millisecond)
		started := time.Now()
		gate.Halt()
		halted := time.Since(started)
		<-done
		stops = append(stops, ms(max(halted, time.Duration(refused.Load()-started.UnixNano()))))
	}
	row("stop while injecting", stops, "")

	// Continuous capture, as during a session.
	runtime.GC()
	before := telemetry.ReadProcess()
	var costs []float64
	changed := 0
	e := perception.NewEngine(perception.NewCapturer(perception.Scope{Kind: perception.ScopeMonitor}), desk{}, perception.Displays,
		perception.Options{OnFrame: func(cost time.Duration, moved bool) {
			if len(costs) < 100000 {
				costs = append(costs, ms(cost))
			}
			if moved {
				changed++
			}
		}})
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	var ages []float64
	var middle telemetry.Process
	started := time.Now()
	for time.Since(started) < *soak {
		time.Sleep(500 * time.Millisecond)
		asked := time.Now()
		if _, err := e.Snapshot(ctx); err != nil {
			fmt.Println("snapshot:", err)
			break
		}
		ages = append(ages, ms(time.Since(asked)))
		if middle.WorkingMB == 0 && time.Since(started) > *soak/2 {
			middle = telemetry.ReadProcess()
		}
	}
	captures, _, backend := e.Stats()
	elapsed := time.Since(started)
	cancel()
	e.Wait()
	after := telemetry.ReadProcess()
	runtime.GC()
	settled := telemetry.ReadProcess()

	fmt.Printf("\nsoak of %v with %s\n", elapsed.Round(time.Second), backend)
	row("capture and diff", costs, "")
	row("fresh snapshot wait", ages, "")
	fmt.Printf("%.1f captures a second, %d with changes\n", float64(captures)/elapsed.Seconds(), changed)
	fmt.Printf("processor %.1f%% of one core\n", 100*(after.CPUSeconds-before.CPUSeconds)/elapsed.Seconds())
	fmt.Printf("memory MB: before %.0f, half way %.0f, end %.0f, after stopping %.0f; heap MB at end %.0f\n",
		before.WorkingMB, middle.WorkingMB, after.WorkingMB, settled.WorkingMB, after.HeapMB)
	fmt.Printf("goroutines: before %d, after stopping %d\n", before.Goroutines, settled.Goroutines)
}
