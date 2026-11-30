package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type desktopApp struct {
	Name  string `json:"name"`
	AppID string `json:"AppID"`
}

type findAppsArgs struct {
	Query string `json:"query" jsonschema:"part of the installed application's name"`
}

func (d *Server) findApps(ctx context.Context, _ *sdk.CallToolRequest, in findAppsArgs) (*sdk.CallToolResult, any, error) {
	query := strings.TrimSpace(in.Query)
	if query == "" || len(query) > 100 || strings.ContainsAny(query, "\x00\r\n") {
		return fail(errors.New("query must be a short application name")), nil, nil
	}
	if r := d.ask(ctx, Look, "desktop_apps", "installed apps", "Find installed apps matching "+quote(query)); r != nil {
		return r, nil, nil
	}
	data, r := d.cmd(ctx, false, "list-apps")
	if r != nil {
		return r, nil, nil
	}
	var apps []desktopApp
	if err := json.Unmarshal(data, &apps); err != nil {
		return fail(errors.New("could not read installed applications")), nil, nil
	}
	var b strings.Builder
	count := 0
	d.mu.Lock()
	for _, app := range apps {
		if app.Name == "" || app.AppID == "" || len(app.Name) > 512 || len(app.AppID) > 2048 || !strings.Contains(strings.ToLower(app.Name), strings.ToLower(query)) {
			continue
		}
		if count == 30 {
			b.WriteString("More matches omitted; use a more specific query.\n")
			break
		}
		id := fmt.Sprintf("app-%x", sha256.Sum256([]byte(app.AppID)))
		d.apps[id] = app
		fmt.Fprintf(&b, "%s  name=%q\n", id, clipText(app.Name, 100))
		count++
	}
	d.mu.Unlock()
	if count == 0 {
		b.WriteString("No installed applications matched.")
	}
	return text(b.String()), nil, nil
}

type launchAppArgs struct {
	ID string `json:"id" jsonschema:"application ID returned by desktop_apps in this run"`
}

func (d *Server) restore(ctx context.Context, _ *sdk.CallToolRequest, in appArgs) (*sdk.CallToolResult, any, error) {
	if err := in.check(); err != nil {
		return fail(err), nil, nil
	}
	if in.WindowID == "" {
		return fail(errors.New("window_id is required; list windows first")), nil, nil
	}
	if r := d.ask(ctx, Act, "desktop_restore", in.App, "Restore a window of "+quote(in.App)); r != nil {
		return r, nil, nil
	}
	args := append([]string{"restore-window"}, in.flags()...)
	return d.done(ctx, true, args...)
}

func (d *Server) launchApp(ctx context.Context, _ *sdk.CallToolRequest, in launchAppArgs) (*sdk.CallToolResult, any, error) {
	d.mu.Lock()
	app, ok := d.apps[in.ID]
	d.mu.Unlock()
	if !ok {
		return fail(errors.New("unknown app ID; search again with desktop_apps")), nil, nil
	}
	if BlockedWindow(app.Name, app.Name) {
		return fail(ErrNeverTouch), nil, nil
	}
	if r := d.ask(ctx, Act, "desktop_launch", app.Name, "Open "+quote(app.Name)); r != nil {
		return r, nil, nil
	}
	if _, r := d.cmd(ctx, false, "launch-app", app.AppID); r != nil {
		return r, nil, nil
	}
	return text("Windows accepted the request to open " + quote(app.Name) + ". Use desktop_windows to find and verify its window; it may take time to appear."), nil, nil
}
