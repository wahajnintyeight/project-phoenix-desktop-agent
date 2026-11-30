package desktop

import "testing"

func TestNeverTouch(t *testing.T) {
	for _, c := range []struct {
		app, title string
		want       bool
	}{
		{"1Password.exe", "Vault", true},
		{"KeePassXC.exe", "db", true},
		{"msedge.exe", "Online Banking - Sign in", true},
		{"chrome.exe", "PayPal: Summary", true},
		{"notepad.exe", "shopping list - Notepad", false},
		{"code.exe", "databank.go - Visual Studio Code", false},
	} {
		if got := BlockedWindow(c.app, c.title); got != c.want {
			t.Errorf("window %q %q: got %v", c.app, c.title, got)
		}
	}
	for host, want := range map[string]bool{
		"www.paypal.com": true, "vault.bitwarden.com": true, "secure.chasebank.com": true,
		"bank.example.co.uk": true, "online.mybank.com:443": true,
		"linkedin.com": false, "databank.worldbank.org": true, "notpaypal.com": false, "example.com": false,
	} {
		if got := BlockedHost(host); got != want {
			t.Errorf("host %q: got %v", host, got)
		}
	}
}

func TestTypesText(t *testing.T) {
	for chord, want := range map[string]bool{
		"a": true, "shift+a": true, "ctrl+v": true, "enter": true, "backspace": true,
		"tab": false, "escape": false, "ctrl+f": false, "alt+left": false,
	} {
		if got := typesText(chord); got != want {
			t.Errorf("%q: got %v", chord, got)
		}
	}
}
