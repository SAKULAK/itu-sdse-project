package tests

import (
	"os/exec"
	"testing"
)

func TestDaggerPipeline(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Dagger integration test in short mode")
	}

	cmd := exec.Command("dagger", "call", "-m", "./ci/tests", "test-all")
	cmd.Dir = "../.."
	out, err := cmd.CombinedOutput()
	if len(out) > 0 {
		t.Log(string(out))
	}
	if err != nil {
		t.Fatalf("dagger test-all failed: %v", err)
	}
}
