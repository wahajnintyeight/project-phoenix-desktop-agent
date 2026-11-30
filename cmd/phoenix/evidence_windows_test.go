package main

import "testing"

func TestConfirmationLine(t *testing.T) {
	for page, want := range map[string]bool{
		"Application received":                      true,
		"Menu\nThank you for applying to Acme!\n":   true,
		"Your application has been submitted.":      true,
		"We’ve received your application":           true,
		"Submit application":                        false,
		"Your application was not submitted":        false,
		"Please complete your application":          false,
		"You will receive an email once we decide.": false,
	} {
		if got := confirmationLine(page) != ""; got != want {
			t.Errorf("%q: got %v", page, got)
		}
	}
}
