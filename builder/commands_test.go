package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeriveAddress(t *testing.T) {
	want := "4441:146b:fe1:d5c6:845a:f126:ba5c:e600"

	got, err := deriveAddress("screenshot")
	if err != nil {
		t.Fatalf("deriveAddress: %v", err)
	}
	if got != want {
		t.Errorf("deriveAddress(screenshot) = %q, want %q", got, want)
	}

	// Input is lowercased before hashing (design D1).
	got2, _ := deriveAddress("SCREENSHOT")
	if got2 != want {
		t.Errorf("deriveAddress(SCREENSHOT) = %q, want %q (case must not matter)", got2, want)
	}

	// Deterministic across calls and builds.
	got3, _ := deriveAddress("screenshot")
	if got3 != got {
		t.Errorf("deriveAddress not deterministic: %q vs %q", got3, got)
	}
}

func TestSlotVar(t *testing.T) {
	if got := slotVar("op1"); got != "addrOp1" {
		t.Errorf("slotVar(op1) = %q, want addrOp1", got)
	}
	if got := slotVar("op12"); got != "addrOp12" {
		t.Errorf("slotVar(op12) = %q, want addrOp12", got)
	}
}

func TestValidateManifest(t *testing.T) {
	valid := []commandDef{{Name: "screenshot", Slot: "op1", Synonyms: []string{"screen"}}}
	if err := validateManifest(valid); err != nil {
		t.Errorf("valid manifest rejected: %v", err)
	}

	dupSlot := []commandDef{{Name: "a", Slot: "op1"}, {Name: "b", Slot: "op1"}}
	if err := validateManifest(dupSlot); err == nil {
		t.Error("duplicate slot must be rejected")
	}

	dupName := []commandDef{{Name: "a", Slot: "op1"}, {Name: "a", Slot: "op2"}}
	if err := validateManifest(dupName); err == nil {
		t.Error("duplicate name must be rejected")
	}

	badSlot := []commandDef{{Name: "a", Slot: "handler"}}
	if err := validateManifest(badSlot); err == nil {
		t.Error("slot outside the op<N> convention must be rejected")
	}

	empty := []commandDef{{Name: "", Slot: "op1"}}
	if err := validateManifest(empty); err == nil {
		t.Error("missing name must be rejected")
	}
}

// Design D9: the builder must refuse two commands that derive the same
// address. Real SHA-256 collisions are not constructible, so the collision
// branch is exercised through an injected derive function.
func TestAddressCollisions(t *testing.T) {
	defs := []commandDef{{Name: "a", Slot: "op1"}, {Name: "b", Slot: "op2"}}

	stub := func(string) (string, error) { return "2001:db8::1", nil }
	if _, err := addressCollisions(defs, stub); err == nil {
		t.Error("identical derived addresses must be rejected")
	} else if !strings.Contains(err.Error(), "same address") {
		t.Errorf("unexpected collision error: %v", err)
	}

	realDerive := func(name string) (string, error) { return deriveAddress(name) }
	if _, err := addressCollisions(defs, realDerive); err != nil {
		t.Errorf("distinct names must not collide: %v", err)
	}
}

func TestCommandLines(t *testing.T) {
	lines, err := commandLines()
	if err != nil {
		t.Fatalf("commandLines: %v", err)
	}
	if len(lines) != len(manifest) {
		t.Fatalf("got %d lines for %d manifest entries", len(lines), len(manifest))
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "/4441:146b:fe1:d5c6:845a:f126:ba5c:e600") {
		t.Errorf("command list missing screenshot address: %q", joined)
	}
	if !strings.Contains(joined, "screenshot") {
		t.Errorf("command list missing screenshot name: %q", joined)
	}
	if !strings.Contains(joined, "/ce63:5c4e:abff:5e4f:56db:a8fb:1e39:ca23") {
		t.Errorf("command list missing shell address: %q", joined)
	}
	if !strings.Contains(joined, "shell") {
		t.Errorf("command list missing shell name: %q", joined)
	}
	if !strings.Contains(joined, "/68ff:63fb:82e0:e5df:ec2a:8496:bf9a:fef6") {
		t.Errorf("command list missing download address: %q", joined)
	}
	if !strings.Contains(joined, "download") {
		t.Errorf("command list missing download name: %q", joined)
	}
	if !strings.Contains(joined, "/ff40:85ad:1573:54dc:8ea6:7a84:8e7c:2270") {
		t.Errorf("command list missing upload address: %q", joined)
	}
	if !strings.Contains(joined, "upload") {
		t.Errorf("command list missing upload name: %q", joined)
	}
}

func TestScanBinary(t *testing.T) {
	defs := []commandDef{{Name: "screenshot", Slot: "op1", Synonyms: []string{"capture"}}}

	write := func(t *testing.T, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "binary.exe")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("clean bytes pass", func(t *testing.T) {
		path := write(t, "totally neutral bytes with nothing interesting")
		offenders, err := scanBinary(path, defs, binaryAllowlist)
		if err != nil {
			t.Fatalf("scanBinary: %v", err)
		}
		if len(offenders) != 0 {
			t.Errorf("clean binary flagged: %v", offenders)
		}
	})

	t.Run("leaked word is reported", func(t *testing.T) {
		path := write(t, "the screenshot command lives here")
		offenders, err := scanBinary(path, defs, binaryAllowlist)
		if err != nil {
			t.Fatalf("scanBinary: %v", err)
		}
		if len(offenders) != 1 || offenders[0] != "screenshot" {
			t.Errorf("expected [screenshot], got %v", offenders)
		}
	})

	t.Run("match is case-insensitive", func(t *testing.T) {
		path := write(t, "SCREENSHOT uppercase leak")
		offenders, err := scanBinary(path, defs, binaryAllowlist)
		if err != nil {
			t.Fatalf("scanBinary: %v", err)
		}
		if len(offenders) != 1 || offenders[0] != "screenshot" {
			t.Errorf("expected case-insensitive hit [screenshot], got %v", offenders)
		}
	})

	t.Run("allowlisted context is ignored", func(t *testing.T) {
		// runtime's captureStack unavoidably contains "capture" (design D7).
		path := write(t, "runtime.captureStack helper padding padding padding")
		offenders, err := scanBinary(path, defs, []string{"capturestack"})
		if err != nil {
			t.Fatalf("scanBinary: %v", err)
		}
		if len(offenders) != 0 {
			t.Errorf("allowlisted symbol flagged: %v", offenders)
		}
	})

	t.Run("allowlisted context does not mask real leaks", func(t *testing.T) {
		// Separate the real leak from the allowlisted symbol by more than
		// the context window, mirroring real binaries where they are far apart.
		filler := strings.Repeat("x", 100)
		path := write(t, "runtime.captureStack "+filler+" our own capture failed here")
		offenders, err := scanBinary(path, defs, []string{"capturestack"})
		if err != nil {
			t.Fatalf("scanBinary: %v", err)
		}
		if len(offenders) != 1 || offenders[0] != "capture" {
			t.Errorf("expected [capture] despite distant allowlisted symbol, got %v", offenders)
		}
	})
}
