package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPollUntilLoaded(t *testing.T) {
	calls := 0
	if !pollUntilLoaded(context.Background(), time.Millisecond, func() (bool, error) { calls++; return calls < 3, nil }) || calls != 3 {
		t.Fatalf("finished page: calls = %d, want loaded after 3", calls)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if pollUntilLoaded(ctx, time.Millisecond, func() (bool, error) { return true, nil }) {
		t.Fatal("a page that never finishes must not be reported as loaded")
	}
	if pollUntilLoaded(context.Background(), time.Millisecond, func() (bool, error) { return false, errors.New("closed") }) {
		t.Fatal("a closed tab must not be reported as loaded")
	}
}
