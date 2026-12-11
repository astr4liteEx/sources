package version

import "testing"

func TestVersion(t *testing.T) {
	if Version == "" {
		t.Fatal("Version is empty")
	}
	if Version != "0.0.0-dev" {
		t.Fatalf("Version = %q, want 0.0.0-dev", Version)
	}
	if got := String(); got != Version {
		t.Fatalf("String() = %q, want %q", got, Version)
	}
}
