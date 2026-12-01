package main

import "testing"

func TestSiteWarning(t *testing.T) {
	for host, want := range map[string]bool{
		"linkedin.com": true, "www.LinkedIn.com": true, "linkedin.com:443": true,
		"notlinkedin.com": false, "linkedin.com.example.net": false, "": false,
	} {
		if got := siteWarning(host) != ""; got != want {
			t.Errorf("%q: got %v", host, got)
		}
	}
}

func TestTrustableSite(t *testing.T) {
	if got := trustableSite("Example.com", "Submit application"); got != "example.com" {
		t.Fatal(got)
	}
	for _, name := range []string{"Pay now", "Delete account", "Place order", "Remove"} {
		if got := trustableSite("example.com", name); got != "" {
			t.Fatalf("%q could be always approved", name)
		}
	}
}

func TestNeedsCheckpoint(t *testing.T) {
	for _, c := range []struct {
		in   checkpointTarget
		want bool
	}{
		{checkpointTarget{Name: "Submit application"}, true},
		{checkpointTarget{Name: "Easy Apply"}, true},
		{checkpointTarget{Name: "Delete"}, true},
		{checkpointTarget{Name: "Pay now"}, true},
		{checkpointTarget{Name: "", Submits: true}, true},          // unlabelled submit button
		{checkpointTarget{Name: "Continue", Submits: true}, true},  // may be the last step
		{checkpointTarget{MultiLine: true}, true},                  // Enter in a message box
		{checkpointTarget{Name: "Search", Submits: true}, false},   // searching
		{checkpointTarget{Name: "Next", Submits: true}, false},     // paging
		{checkpointTarget{Submits: true, SearchForm: true}, false}, // Enter in a search box
		{checkpointTarget{Name: "Apply filters"}, false},
		{checkpointTarget{Name: "About us"}, false},
		{checkpointTarget{Name: "Senior engineer to remove technical debt from our order platform, remote"}, false},
	} {
		if got := needsCheckpoint(c.in); got != c.want {
			t.Errorf("%+v: got %v", c.in, got)
		}
	}
}
