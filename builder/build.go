package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// buildMode reports the build mode name for the given options (design D1
// of harden-build-metadata: garble is opt-in via -obfuscate; plain stays
// the default).
func buildMode(opts options) string {
	if opts.obfuscate {
		return "obfuscated"
	}
	return "plain"
}

// buildEnv returns the compile environment for the agent: the agent is
// Windows-only by spec, so the builder always forces the Windows/amd64
// target with CGO disabled (pure Go — no cross cgo toolchain needed),
// regardless of the host OS the builder itself runs on. Entries are
// appended after os.Environ(); os/exec uses the last value for duplicate
// keys, so these overrides win over any inherited host setting.
func buildEnv() []string {
	return append(os.Environ(),
		"GOOS=windows",
		"GOARCH=amd64",
		"CGO_ENABLED=0",
	)
}

// build compiles ./agent with the token, chat ID and one derived command
// address per manifest slot injected via `-ldflags -X` (designs D1, D3, D6),
// then verifies the produced binary is free of banned words (design D7).
// Plain builds use `go build -trimpath`; -obfuscate builds use garble with
// literal encryption, symbol obfuscation, and build-info removal.
// Compiler output is streamed; failures are surfaced with a non-zero exit
// via main.
func build(opts options) (string, error) {
	mode := buildMode(opts)

	if _, err := os.Stat("go.mod"); err != nil {
		return mode, fmt.Errorf("go.mod not found: run the builder from the repository root")
	}
	if err := validateManifest(manifest); err != nil {
		return mode, err
	}

	// Resolve the fixed target UTC offset baked into the agent (design D2
	// of add-timezone-gate). validate() already checked the value; resolve
	// again here to get the seconds for ldflags.
	offsetSeconds, err := resolveTimezone(opts.timezone)
	if err != nil {
		return mode, fmt.Errorf("resolving -timezone %q: %w", opts.timezone, err)
	}

	if opts.obfuscate {
		if _, err := exec.LookPath("garble"); err != nil {
			return mode, fmt.Errorf("garble not found: install it with 'go install mvdan.cc/garble@v0.15.0' (pinned; v0.18 requires Go >= 1.27)")
		}
	}

	// Plain package-level string vars (struct fields are not supported by -X).
	ldflags := fmt.Sprintf("-X main.agentToken=%s -X main.agentChatID=%s -X main.agentUTCOffset=%d", opts.token, opts.chatID, offsetSeconds)
	for _, def := range manifest {
		addr, err := deriveAddress(def.Name)
		if err != nil {
			return mode, fmt.Errorf("deriving address for slot %s: %w", def.Slot, err)
		}
		ldflags += fmt.Sprintf(" -X main.%s=%s", slotVar(def.Slot), addr)
	}

	if dir := filepath.Dir(opts.out); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return mode, fmt.Errorf("creating output directory %s: %w", dir, err)
		}
	}

	// Plain path: -trimpath keeps local filesystem paths out of the binary
	// (design D6 of telegram-screenshot-agent). Obfuscated path: garble with
	// literal encryption, symbol/path obfuscation, and -tiny to remove the
	// build info block entirely (designs D1-D3 of harden-build-metadata).
	// -buildvcs=false in both modes: VCS stamping must never leak commit info.
	var cmd *exec.Cmd
	if mode == "obfuscated" {
		cmd = exec.Command("garble", "-literals", "-tiny", "-seed=random", "build",
			"-buildvcs=false", "-ldflags", ldflags, "-o", opts.out, "./agent")
	} else {
		cmd = exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", ldflags, "-o", opts.out, "./agent")
	}
	cmd.Env = buildEnv()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return mode, fmt.Errorf("build failed: %w", err)
	}

	offenders, err := scanBinary(opts.out, manifest, binaryAllowlist)
	if err != nil {
		return mode, fmt.Errorf("scanning built binary: %w", err)
	}
	if len(offenders) > 0 {
		os.Remove(opts.out)
		return mode, fmt.Errorf("banned words found in built binary: %s", strings.Join(offenders, ", "))
	}
	return mode, nil
}
