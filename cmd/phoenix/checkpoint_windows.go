package main

// The submit checkpoint: before the agent clicks or presses something that would send, pay,
// delete or submit, Phoenix itself stops and asks. It is enforced here, outside the model, and
// errs toward asking. It covers Phoenix's browser tools only, not desktop control.

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"phoenix/internal/browser"
	"phoenix/internal/config"
	"phoenix/internal/desktop"
)

// checkpointTarget is what a click or key press is about to act on.
type checkpointTarget struct {
	Name       string   `json:"name"`
	Submits    bool     `json:"submits"`    // a submit control, or Enter inside a form
	SearchForm bool     `json:"searchForm"` // submitting it only searches or filters
	MultiLine  bool     `json:"multiLine"`  // Enter may send a message from here
	Fields     []string `json:"fields"`     // "Label: value", secrets left out
}

var (
	riskyName = regexp.MustCompile(`(?i)\b(submit|send|apply|pay|buy|order|checkout|purchase|subscribe|unsubscribe|book|reserve|confirm|delete|remove|publish|post|share|transfer|donate|withdraw|accept|sign up|register)\b`)
	safeName  = regexp.MustCompile(`(?i)^(search|find|go|next|back|previous|filter|apply filters?|show results|clear)\b`)
)

// needsCheckpoint decides from the target alone, so it can be tested without a page.
func needsCheckpoint(t checkpointTarget) bool {
	name := strings.TrimSpace(t.Name)
	if safeName.MatchString(name) {
		return false
	}
	// A long name is a headline or a card, not a command button.
	if len([]rune(name)) <= 60 && riskyName.MatchString(name) {
		return true
	}
	return !t.SearchForm && (t.Submits || t.MultiLine)
}

// alwaysAsk are steps that cost money or destroy something: "Always approve" never covers them.
var alwaysAsk = regexp.MustCompile(`(?i)\b(pay|buy|order|checkout|purchase|subscribe|donate|transfer|withdraw|delete|remove)\b`)

// trustableSite is the host the user may always approve for this target, or "".
func trustableSite(host, name string) string {
	if alwaysAsk.MatchString(name) {
		return ""
	}
	return strings.ToLower(host)
}

func siteTrusted(site string) bool {
	trusted := false
	if site != "" && cfgStore != nil {
		cfgStore.View(func(c *config.Config) { trusted = slices.Contains(c.Browser.TrustedSites, site) })
	}
	return trusted
}

func setSiteTrusted(site string, on bool) error {
	if cfgStore == nil {
		return errors.New("settings could not be loaded")
	}
	return cfgStore.Update(func(c *config.Config) {
		// A new slice: readers may still hold the old one.
		sites := slices.DeleteFunc(slices.Clone(c.Browser.TrustedSites), func(s string) bool { return s == site })
		if on {
			sites = append(sites, site)
		}
		c.Browser.TrustedSites = sites
	})
}

func submitCheckpointOn() bool {
	off := false
	if cfgStore != nil {
		cfgStore.View(func(c *config.Config) { off = c.Browser.AutoSubmit })
	}
	return !off
}

// describeTarget reads a click target (this) or, for a key press, the focused element.
const describeTarget = `function(key){
const el=key?document.activeElement:(this.nodeType===1?this:this.parentElement);
const none={name:"",submits:false,searchForm:false,multiLine:false,fields:[]};
if(!el||el===document.body)return none;
const text=e=>(e.getAttribute("aria-label")||e.innerText||e.value||e.title||"").replace(/\s+/g," ").trim().slice(0,120);
const control=el.closest("button,input,a,[role=button]")||el;
const tag=control.tagName,type=(control.getAttribute("type")||"").toLowerCase();
const form=control.form||control.closest("form");
const isButton=tag==="BUTTON"||control.getAttribute("role")==="button"||(tag==="INPUT"&&["submit","button","image"].includes(type));
const submitControl=!!form&&((tag==="BUTTON"&&(type===""||type==="submit"))||(tag==="INPUT"&&(type==="submit"||type==="image")));
const searchForm=control.type==="search"||(!!form&&(form.getAttribute("role")==="search"||(form.getAttribute("method")||"").toLowerCase()==="get"||!!form.querySelector("input[type=search]")));
let submits=submitControl,multiLine=false,name=text(control);
if(key==="Enter"){
 multiLine=control.isContentEditable||tag==="TEXTAREA";
 submits=submitControl||(!!form&&tag==="INPUT");
 if(!isButton&&tag!=="A"){const b=form&&form.querySelector("button[type=submit],button:not([type]),input[type=submit]");name=b?text(b):""}
}else if(key==="Space"){
 if(!isButton)return none;
}else if(!isButton&&tag!=="A"){submits=false}
const fields=[];
if(form)for(const f of form.elements){
 if(fields.length>=8)break;
 const t=(f.type||"").toLowerCase();
 if(["password","hidden","submit","button","reset","image"].includes(t))continue;
 if(/pass|otp|one-time|cc-|card|cvv|cvc|ssn|secret|token|pin/i.test((f.autocomplete||"")+" "+(f.name||"")+" "+(f.id||"")))continue;
 if((t==="checkbox"||t==="radio")&&!f.checked)continue;
 let v=t==="file"?Array.from(f.files||[]).map(x=>x.name).join(", "):String(f.value||"");
 if(!v.trim())continue;
 const label=(f.labels&&f.labels[0]&&f.labels[0].innerText)||f.getAttribute("aria-label")||f.name||t;
 fields.push(label.replace(/\s+/g," ").trim().slice(0,40)+": "+v.replace(/\s+/g," ").trim().slice(0,60));
}
return {name:name,submits:submits,searchForm:searchForm,multiLine:multiLine,fields:fields};
}`

// checkpointFor reports whether a browser call must wait for the user, and what to show.
// site is set when the user may choose to always approve this kind of step there.
func checkpointFor(ctx context.Context, call browser.Call) (summary, site string, needed bool) {
	switch call.Tool {
	case "browser_click", "browser_click_text", "browser_press":
	default:
		return "", "", false
	}
	args, err := decodeBrowserCall(call)
	if err != nil {
		return "", "", false // the call itself will fail
	}
	tabID := browserArgsTabID(args)
	state, err := browserTab(ctx, tabID)
	if err != nil || state.Kind != kindWeb || state.Epoch == 0 {
		return "", "", false
	}
	key, nodeID := "", 0
	switch a := args.(type) {
	case browser.PressArgs:
		if a.Key != "Enter" && a.Key != "Space" {
			return "", "", false
		}
		key = a.Key
	case browser.RefArgs:
		ref, err := browserCachedRef(tabID, a.Ref, state.Epoch)
		if err != nil || !browserClickableRole(ref.Role) {
			return "", "", false
		}
		nodeID = ref.BackendNodeID
	case browser.ClickTextArgs:
		// The same lookup the click itself will do.
		session := browserSessionFor(tabID)
		session.opMu.Lock()
		_, err := browserAccessibilitySnapshot(ctx, state, browser.SnapshotArgs{TabID: tabID, Query: a.Text}, session)
		ref, ok := bestClickTarget(session.snapshot.refs, a.Text)
		if ok {
			nodeID = session.snapshot.refs[ref].BackendNodeID
		}
		session.opMu.Unlock()
		if err != nil || !ok {
			return "", "", false // nothing to click
		}
	}

	target, err := readTarget(ctx, state, nodeID, key)
	if err == nil && !needsCheckpoint(target) {
		return "", "", false
	}
	what := "Press " + key
	if key == "" {
		what = "Click"
	}
	if err != nil {
		// Unreadable target: ask rather than guess.
		return what + " on a control Phoenix could not inspect, at " + browserApp(state.Host), "", true
	}
	if target.Name != "" {
		what += " \"" + approvalBrowserText(target.Name, 80) + "\""
	}
	summary = what + " on " + browserApp(state.Host)
	// Before the fields, so clipping never drops it.
	if warning := siteWarning(state.Host); warning != "" {
		summary += "\n" + warning
	}
	for _, f := range target.Fields {
		summary += "\n" + approvalBrowserText(f, 110)
	}
	return summary, trustableSite(state.Host, target.Name), true
}

// siteWarning is the account risk to show on the checkpoint for a site, or "".
func siteWarning(host string) string {
	host, _, _ = strings.Cut(strings.ToLower(host), ":")
	if host == "linkedin.com" || strings.HasSuffix(host, ".linkedin.com") {
		return "Warning: LinkedIn's terms forbid automation. Your account could be restricted."
	}
	return ""
}

func readTarget(ctx context.Context, state browserTabState, nodeID int, key string) (checkpointTarget, error) {
	var target checkpointTarget
	var object struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	var err error
	if key == "" {
		err = cdpCallJSON(ctx, state.ID, state.Epoch, "DOM.resolveNode", map[string]any{"backendNodeId": nodeID}, &object)
	} else {
		err = cdpCallJSON(ctx, state.ID, state.Epoch, "Runtime.evaluate", map[string]any{"expression": "document"}, &object)
	}
	if err != nil {
		return target, err
	}
	id := object.Object.ObjectID + object.Result.ObjectID
	var result struct {
		Result struct {
			Value *checkpointTarget `json:"value"`
		} `json:"result"`
	}
	err = cdpCallJSON(ctx, state.ID, state.Epoch, "Runtime.callFunctionOn", map[string]any{
		"objectId": id, "functionDeclaration": describeTarget,
		"arguments": []any{map[string]any{"value": key}}, "returnByValue": true,
	}, &result)
	if err == nil && result.Result.Value == nil {
		err = context.Canceled
	}
	if err != nil {
		return target, err
	}
	return *result.Result.Value, nil
}

// neverTouchCall reports whether a browser call would read or act on a never-touch site.
func neverTouchCall(ctx context.Context, call browser.Call) bool {
	args, err := decodeBrowserCall(call)
	if err != nil {
		return false
	}
	switch a := args.(type) {
	case browser.NavigateArgs:
		return desktop.BlockedHost(browserHost(a.URL))
	case browser.OpenTabArgs:
		return desktop.BlockedHost(browserHost(a.URL))
	}
	// Closing or switching away from such a tab is harmless.
	if call.Tool == "browser_tabs" || call.Tool == "browser_close_tab" {
		return false
	}
	state, err := browserTab(ctx, browserArgsTabID(args))
	return err == nil && desktop.BlockedHost(state.Host)
}

// checkpointLookup is how a call is judged; tests replace it.
var checkpointLookup = checkpointFor

// passCheckpoint waits for the user's answer. With no way to ask, the answer is no.
func passCheckpoint(ctx context.Context, run *browserRun, call browser.Call) bool {
	summary, site, needed := checkpointLookup(ctx, call)
	if !needed {
		return true
	}
	asked := submitCheckpointOn() && !siteTrusted(site)
	allowed := !asked || askCheckpoint(ctx, run, summary, site)
	// The user may take minutes to answer, and the page can change meanwhile. Judge the call
	// again: if it would now do something other than what was approved, the approval does not
	// cover it.
	if allowed && asked && !approvalStillCovers(summary, func() (string, bool) {
		again, _, stillNeeded := checkpointLookup(ctx, call)
		return again, stillNeeded
	}) {
		return false
	}
	if allowed {
		noteSubmit(checkpointTab(call))
	}
	return allowed
}

// approvalStillCovers reports whether the step about to run is the one that was approved. A
// step that is no longer risky is fine; a risky one must read exactly as it did on the card.
func approvalStillCovers(approved string, current func() (string, bool)) bool {
	now, stillNeeded := current()
	return !stillNeeded || now == approved
}

func checkpointTab(call browser.Call) int {
	args, err := decodeBrowserCall(call)
	if err != nil {
		return 0
	}
	return browserArgsTabID(args)
}

func askCheckpoint(ctx context.Context, run *browserRun, summary, site string) bool {
	if run.confirm == nil {
		return false
	}
	approver := desktop.HTTPApprover{URL: run.confirm.URL, Token: run.confirm.Token}
	allowed, err := approver.Approve(ctx, desktop.Request{
		// A fresh tool name each time, so one approval never covers the next.
		Class: desktop.Act, Tool: "submit-" + randomSnapshotNonce(), App: "Phoenix browser",
		Summary: summary, Checkpoint: true, Site: site,
	})
	return err == nil && allowed
}
