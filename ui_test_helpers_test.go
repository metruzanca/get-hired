package main

import (
	"os"
	"os/exec"
	"testing"
)

func requireChrome(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("google-chrome"); err == nil {
		return
	}
	if os.Getenv("GH_REQUIRE_UI_TESTS") == "1" {
		t.Fatal("google-chrome is required for UI tests but was not found")
	}
	t.Skip("google-chrome is not installed")
}
