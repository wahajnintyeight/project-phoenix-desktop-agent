package main

// Evidence of success: an application counts as "applied" only when Phoenix itself sees it. A
// submit click or key press must have gone through in a tab, that tab must now show a
// confirmation message, and Phoenix saves what it saw to the file library.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"phoenix/internal/library"
)

const submitProofWindow = 10 * time.Minute

var recentSubmits = struct {
	sync.Mutex
	byTab map[int]time.Time
}{byTab: map[int]time.Time{}}

func noteSubmit(tabID int) {
	recentSubmits.Lock()
	defer recentSubmits.Unlock()
	recentSubmits.byTab[tabID] = time.Now()
}

var confirmationText = regexp.MustCompile(`(?i)(thank(s| you) for (applying|your application|your submission)` +
	`|(your )?application (has been |was |is )?(successfully )?(received|submitted|sent)\b` +
	`|we(['’]ve| have)? (received|got) your (application|submission)` +
	`|(form|submission) (has been |was )?(successfully )?(received|submitted)\b` +
	`|successfully (applied|submitted))`)

// confirmationLine returns the line of a page that says a submission arrived, or "".
func confirmationLine(page string) string {
	for _, line := range strings.Split(page, "\n") {
		if line = strings.TrimSpace(line); confirmationText.MatchString(line) {
			return clipBrowser(line, 200)
		}
	}
	return ""
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} ._-]+`)

// captureApplicationProof looks at the tabs where something was just submitted. On success it
// returns the library path of the saved capture. It runs on a tool goroutine.
func captureApplicationProof(lib *library.Store, label string) (string, error) {
	recentSubmits.Lock()
	var candidates []int
	for id, at := range recentSubmits.byTab {
		if time.Since(at) > submitProofWindow {
			delete(recentSubmits.byTab, id)
			continue
		}
		candidates = append(candidates, id)
	}
	recentSubmits.Unlock()
	if len(candidates) == 0 {
		return "", errors.New("no submit went through in a browser tab in the last 10 minutes")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, id := range candidates {
		state, err := browserTab(ctx, id)
		if err != nil || state.Kind != kindWeb || state.Epoch == 0 {
			continue
		}
		var r struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if err := cdpCallJSON(ctx, id, state.Epoch, "Runtime.evaluate", map[string]any{
			"expression": `(document.body?document.body.innerText:"").slice(0,6000)`, "returnByValue": true,
		}, &r); err != nil {
			continue
		}
		line := confirmationLine(r.Result.Value)
		if line == "" {
			continue
		}
		name := strings.TrimSpace(unsafeName.ReplaceAllString(label, " "))
		name = clipBrowser(time.Now().Format("2006-01-02 150405")+" "+name, 80)
		name = strings.TrimSuffix(name, "…")
		const dir = "applications/proof"
		text := fmt.Sprintf("Captured by Phoenix %s\nAddress: %s\nConfirmation: %s\n\n%s\n", time.Now().Format(time.RFC1123), state.URL, line, r.Result.Value)
		path, err := lib.Put(dir, name+".txt", []byte(text), "agent", state.URL)
		if err != nil {
			return "", fmt.Errorf("the confirmation could not be saved: %w", err)
		}
		// The picture is a bonus: a background or minimized tab may have nothing to capture.
		if shot, err := browserScreenshot(ctx, state); err == nil {
			_, _ = lib.Put(dir, name+".jpg", shot.Image, "agent", state.URL)
		}
		// One submission proves one application.
		recentSubmits.Lock()
		delete(recentSubmits.byTab, id)
		recentSubmits.Unlock()
		return path, nil
	}
	return "", errors.New("the page after submitting shows no confirmation message")
}
