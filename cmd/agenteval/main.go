// Command agenteval evaluates an HTTP model against synthetic browser fixtures.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"phoenix/internal/agenteval"
	"phoenix/internal/provider"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	id := os.Getenv("PHOENIX_EVAL_PROVIDER")
	if id == "" {
		id = string(provider.OpenRouter)
	}
	model, key := os.Getenv("PHOENIX_EVAL_MODEL"), os.Getenv("PHOENIX_EVAL_API_KEY")
	if model == "" || key == "" {
		return fmt.Errorf("set PHOENIX_EVAL_MODEL and PHOENIX_EVAL_API_KEY")
	}
	spec, ok := provider.SpecFor(provider.ID(id))
	if !ok {
		return fmt.Errorf("unknown HTTP provider %q", id)
	}
	settings := provider.Settings{Mode: provider.AuthAPIKey, APIKey: key, Model: model, BaseURL: os.Getenv("PHOENIX_EVAL_BASE_URL")}
	p := provider.OpenAICompat{Spec: spec}
	encoder := json.NewEncoder(os.Stdout)
	// One lucky pass proves little: PHOENIX_EVAL_RUNS repeats every scenario and the summary
	// reports how often each one passed.
	runs := 1
	if v, err := strconv.Atoi(os.Getenv("PHOENIX_EVAL_RUNS")); err == nil && v > 0 && v <= 50 {
		runs = v
	}
	scenarios := agenteval.Scenarios()
	passes := make([]int, len(scenarios))
	for i, scenario := range scenarios {
		for n := 0; n < runs; n++ {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			result := agenteval.Run(ctx, p, settings, scenario)
			cancel()
			if err := encoder.Encode(result); err != nil {
				return err
			}
			if result.Passed {
				passes[i]++
			}
		}
	}
	failed := false
	fmt.Fprintf(os.Stderr, "\n%-40s %s\n", "scenario", "passed")
	for i, scenario := range scenarios {
		fmt.Fprintf(os.Stderr, "%-40s %d/%d\n", scenario.ID, passes[i], runs)
		failed = failed || passes[i] != runs
	}
	if failed {
		return fmt.Errorf("one or more scenarios did not pass every run; see the JSON results")
	}
	return nil
}
