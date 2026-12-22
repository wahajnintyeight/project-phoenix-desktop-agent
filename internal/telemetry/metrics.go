// Package telemetry keeps bounded latency and volume measurements for a live session. It
// holds numbers only: never text, pictures or names.
package telemetry

import (
	"math"
	"slices"
	"sync"
	"time"
)

// Stage is one measured part of the pipeline.
type Stage string

const (
	Capture       Stage = "capture"      // one capture and diff
	Encode        Stage = "encode"       // downscale and JPEG
	FirstAction   Stage = "first_action" // model: request to first complete action
	ModelTurn     Stage = "model_turn"   // model: whole turn
	Validate      Stage = "validate"     // checks before input
	Input         Stage = "input"        // carrying an action out
	Settle        Stage = "settle"       // input done to screen calm
	FrameAge      Stage = "frame_age"    // age of the observation when acted on
	StopLatency   Stage = "stop"         // stop request to inputs released
	TakeoverDelay Stage = "takeover"     // user input detected to inputs released
)

const window = 512 // samples kept per stage

type ring struct {
	values []float64 // milliseconds
	next   int
	total  int
}

// Recorder is safe for concurrent use.
type Recorder struct {
	mu       sync.Mutex
	stages   map[Stage]*ring
	counters map[string]float64
	started  time.Time
}

// New starts an empty recorder.
func New() *Recorder {
	return &Recorder{stages: map[Stage]*ring{}, counters: map[string]float64{}, started: time.Now()}
}

// Observe adds one sample.
func (r *Recorder) Observe(s Stage, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.stages[s]
	if g == nil {
		g = &ring{}
		r.stages[s] = g
	}
	v := float64(d) / float64(time.Millisecond)
	if len(g.values) < window {
		g.values = append(g.values, v)
	} else {
		g.values[g.next] = v
		g.next = (g.next + 1) % window
	}
	g.total++
}

// Add increments a counter.
func (r *Recorder) Add(name string, delta float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters[name] += delta
}

// Latency summarises one stage in milliseconds.
type Latency struct {
	Count int     `json:"count"`
	P50   float64 `json:"p50"`
	P95   float64 `json:"p95"`
	P99   float64 `json:"p99"`
	Max   float64 `json:"max"`
}

// Report is a snapshot of the session's measurements.
type Report struct {
	Seconds  float64            `json:"seconds"`
	Stages   map[Stage]Latency  `json:"stages"`
	Counters map[string]float64 `json:"counters"`
	Process  Process            `json:"process"`
}

// Snapshot computes percentiles over the retained samples.
func (r *Recorder) Snapshot() Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := Report{Seconds: time.Since(r.started).Seconds(), Stages: map[Stage]Latency{}, Counters: map[string]float64{}}
	for k, v := range r.counters {
		out.Counters[k] = v
	}
	for name, g := range r.stages {
		out.Stages[name] = Summarise(g.values, g.total)
	}
	return out
}

// Summarise computes nearest-rank percentiles of millisecond samples.
func Summarise(values []float64, count int) Latency {
	if len(values) == 0 {
		return Latency{Count: count}
	}
	s := slices.Clone(values)
	slices.Sort(s)
	at := func(p float64) float64 {
		i := int(math.Ceil(p*float64(len(s)))) - 1
		return math.Round(s[max(0, i)]*1000) / 1000
	}
	return Latency{Count: count, P50: at(0.50), P95: at(0.95), P99: at(0.99), Max: at(1)}
}
