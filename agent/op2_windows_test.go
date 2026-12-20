package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTruncateTail(t *testing.T) {
	t.Run("short output unchanged", func(t *testing.T) {
		got := truncateTail("hello world", outputBudget)
		if got != "hello world" {
			t.Errorf("truncateTail short = %q, want unchanged", got)
		}
	})

	t.Run("long output keeps tail with marker", func(t *testing.T) {
		long := strings.Repeat("a", 5000) + "END"
		got := truncateTail(long, outputBudget)
		runes := []rune(got)
		if len(runes) != outputBudget {
			t.Errorf("truncated length = %d, want %d", len(runes), outputBudget)
		}
		if !strings.HasPrefix(got, truncationMarker) {
			t.Errorf("truncated output missing marker: %q", got[:20])
		}
		if !strings.HasSuffix(got, "END") {
			t.Errorf("tail not kept: %q", got[len(got)-10:])
		}
	})

	t.Run("budget respected with multi-byte runes", func(t *testing.T) {
		long := strings.Repeat("é", 6000) // 2 bytes per rune
		got := truncateTail(long, outputBudget)
		if len([]rune(got)) != outputBudget {
			t.Errorf("rune-based budget not respected: %d runes", len([]rune(got)))
		}
	})
}

func TestRunProcessEcho(t *testing.T) {
	old := processTimeout
	processTimeout = 30 * time.Second
	t.Cleanup(func() { processTimeout = old })

	out, code, err := runProcess(context.Background(), "echo hello")
	if err != nil {
		t.Fatalf("runProcess: %v", err)
	}
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if !strings.Contains(out, "hello") {
		t.Errorf("output missing 'hello': %q", out)
	}
}

func TestRunProcessNonZeroExit(t *testing.T) {
	old := processTimeout
	processTimeout = 30 * time.Second
	t.Cleanup(func() { processTimeout = old })

	// Non-zero exit is a normal result, not an error (design D4).
	out, code, err := runProcess(context.Background(), "exit 3")
	if err != nil {
		t.Fatalf("runProcess: %v", err)
	}
	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	_ = out
}

func TestRunProcessTimeout(t *testing.T) {
	old := processTimeout
	processTimeout = 300 * time.Millisecond
	t.Cleanup(func() { processTimeout = old })

	// A command that outlives the shortened timeout must produce the
	// timeout error (design D6), with the poll loop unaffected.
	_, _, err := runProcess(context.Background(), "ping -n 5 127.0.0.1")
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected timeout error, got: %v", err)
	}
}

func TestRunProcessSpawnFailure(t *testing.T) {
	old := processTimeout
	processTimeout = 5 * time.Second
	t.Cleanup(func() { processTimeout = old })

	t.Setenv("COMSPEC", "")
	_, _, err := runProcess(context.Background(), "echo hi")
	if err == nil {
		t.Fatal("expected spawn failure when COMSPEC is unset")
	}
	if !strings.Contains(err.Error(), "COMSPEC") {
		t.Errorf("error must mention COMSPEC, got: %v", err)
	}
}

// Spec: empty args get a usage reply and nothing executes.
func TestOp2EmptyArgsUsage(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	err := d.op2(context.Background(), &Message{Chat: Chat{ID: 555123}}, "   ")
	if err == nil {
		t.Fatal("empty args must produce a usage error")
	}
	if !strings.Contains(err.Error(), "command line required") {
		t.Errorf("expected usage error, got: %v", err)
	}
}
