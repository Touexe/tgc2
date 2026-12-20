package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseArgsValid(t *testing.T) {
	opts, err := parseArgs([]string{
		"-token", "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ",
		"-chat-id", "555123",
	})
	if err != nil {
		t.Fatalf("expected valid flags to pass, got: %v", err)
	}
	if opts.token != "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ" {
		t.Errorf("token not parsed: %q", opts.token)
	}
	if opts.chatID != "555123" {
		t.Errorf("chat id not parsed: %q", opts.chatID)
	}
	if opts.out != "./agent.exe" {
		t.Errorf("default -out should be ./agent.exe, got %q", opts.out)
	}
}

func TestParseArgsCustomOut(t *testing.T) {
	opts, err := parseArgs([]string{
		"-token", "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ",
		"-chat-id", "555123",
		"-out", `C:\deploy\myagent.exe`,
	})
	if err != nil {
		t.Fatalf("expected valid flags to pass, got: %v", err)
	}
	if opts.out != `C:\deploy\myagent.exe` {
		t.Errorf("custom -out not parsed: %q", opts.out)
	}
}

func TestParseArgsValidation(t *testing.T) {
	valid := "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ"
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "missing token",
			args:    []string{"-chat-id", "555123"},
			wantErr: "-token is required",
		},
		{
			name:    "missing chat id",
			args:    []string{"-token", valid},
			wantErr: "-chat-id is required",
		},
		{
			name:    "malformed token (no colon/secret)",
			args:    []string{"-token", "notatoken", "-chat-id", "555123"},
			wantErr: "-token is malformed",
		},
		{
			name:    "malformed token (secret too short)",
			args:    []string{"-token", "123456:SHORT", "-chat-id", "555123"},
			wantErr: "-token is malformed",
		},
		{
			name:    "non-numeric chat id",
			args:    []string{"-token", valid, "-chat-id", "abc"},
			wantErr: "-chat-id must be an integer",
		},
		{
			name:    "empty chat id",
			args:    []string{"-token", valid, "-chat-id", ""},
			wantErr: "-chat-id is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(tc.args)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

// Design harden-build-metadata D1: garble is opt-in; plain is the default.
func TestObfuscateFlag(t *testing.T) {
	token := "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ"
	opts, err := parseArgs([]string{"-token", token, "-chat-id", "555123"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.obfuscate {
		t.Error("obfuscate must default to false (plain build)")
	}

	opts, err = parseArgs([]string{"-token", token, "-chat-id", "555123", "-obfuscate"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if !opts.obfuscate {
		t.Error("-obfuscate must set the flag")
	}
}

func TestBuildMode(t *testing.T) {
	if got := buildMode(options{}); got != "plain" {
		t.Errorf("buildMode default = %q, want plain", got)
	}
	if got := buildMode(options{obfuscate: true}); got != "obfuscated" {
		t.Errorf("buildMode with -obfuscate = %q, want obfuscated", got)
	}
}

// Design builder-targets-windows D1: the compile environment forces
// Windows/amd64 with CGO disabled, overriding any inherited host setting.
func TestBuildEnv(t *testing.T) {
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "arm64")
	t.Setenv("CGO_ENABLED", "1")

	env := buildEnv()

	for _, want := range []string{"GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0"} {
		if !slices.Contains(env, want) {
			t.Errorf("buildEnv missing %q", want)
		}
	}

	// Override precedence: our entries must come after the inherited ones
	// so the last duplicate value is ours (os/exec semantics).
	if idxInherited := indexOf(env, "GOOS=linux"); idxInherited >= 0 {
		if idxOurs := indexOf(env, "GOOS=windows"); idxOurs < idxInherited {
			t.Error("GOOS=windows must be appended after any inherited GOOS")
		}
	}
}

func indexOf(env []string, want string) int {
	for i, e := range env {
		if e == want {
			return i
		}
	}
	return -1
}

// Token regex table for the boundary cases the flag validation relies on.
func TestTokenRegex(t *testing.T) {
	cases := []struct {
		token string
		want  bool
	}{
		{"123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ", true},
		{"1:a1234567890123456789012345678901", true},
		{"123456:short", false},
		{"no-number:ABC-DEF1234ghIkl-zyx57W2P1s7tQ", false},
		{"123456 ABC-DEF1234ghIkl-zyx57W2P1s7tQ", false},
		{"123456:has spaces 12345678901234567890", false},
	}
	for _, tc := range cases {
		if got := tokenRe.MatchString(tc.token); got != tc.want {
			t.Errorf("tokenRe.MatchString(%q) = %v, want %v", tc.token, got, tc.want)
		}
	}
}
