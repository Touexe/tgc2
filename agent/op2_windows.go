package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// processTimeout is the hard execution timeout (design D6); a var so tests
// can shorten it.
var processTimeout = 120 * time.Second

// creationFlagNoWindow is CREATE_NO_WINDOW as a raw value (design D2: we
// own the constant name; the API value is a number). Combined with
// HideWindow it keeps command execution from flashing a console window on
// the target desktop.
const creationFlagNoWindow = 0x08000000

// outputBudget leaves headroom under Telegram's 4096-character sendMessage
// limit (design D5).
const outputBudget = 3900

// truncationMarker prefixes the reply when output was cut (design D5).
const truncationMarker = "…(output truncated)\n"

// op2 handles the shell command (address injected by the builder): execute
// the args as a command line via the %COMSPEC% interpreter and reply with
// the combined output and exit status.
func (d *dispatcher) op2(ctx context.Context, msg *Message, args string) error {
	if strings.TrimSpace(args) == "" {
		return fmt.Errorf("usage: command line required")
	}

	out, code, err := runProcess(ctx, args)
	if err != nil {
		// Timeout and spawn failures are handler errors; carry any partial
		// output so silence is never mistaken for success (design D6).
		if strings.TrimSpace(out) != "" {
			return fmt.Errorf("%v — partial output:\n%s", err, truncateTail(out, outputBudget))
		}
		return err
	}

	reply := out
	switch {
	case code != 0:
		reply = fmt.Sprintf("exit %d\n%s", code, out)
	case strings.TrimSpace(out) == "":
		reply = "(no output)"
	}
	return d.client.SendMessage(ctx, truncateTail(reply, outputBudget))
}

// runProcess executes cmdline through the interpreter named by COMSPEC with
// `/C` (design D1): hidden window (design D2), no stdin, inherited
// environment, combined stdout/stderr (design D3), hard timeout (design
// D6). Returns the leniently decoded output and the exit status; non-zero
// exits are normal results, not errors. Kill/spawn failures return errors.
func runProcess(ctx context.Context, cmdline string) (string, int, error) {
	comspec := os.Getenv("COMSPEC")
	if strings.TrimSpace(comspec) == "" {
		return "", 0, errors.New("interpreter unavailable: COMSPEC is not set")
	}

	ctx, cancel := context.WithTimeout(ctx, processTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, comspec, "/C", cmdline)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: creationFlagNoWindow,
	}

	var out bytes.Buffer
	cmd.Stdout = &out // os/exec serializes identical writers into one pipe
	cmd.Stderr = &out

	runErr := cmd.Run()
	text := strings.ToValidUTF8(out.String(), string(utf8.RuneError))

	if ctx.Err() == context.DeadlineExceeded {
		return text, 0, fmt.Errorf("timed out after %s", processTimeout)
	}
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			return text, ee.ExitCode(), nil // non-zero exit is a normal result
		}
		return text, 0, runErr // spawn failure
	}
	return text, 0, nil
}

// truncateTail bounds s to budget runes, keeping the tail (design D5: the
// end of a command's output is usually the useful part) and prefixing an
// explicit marker when anything was dropped.
func truncateTail(s string, budget int) string {
	r := []rune(s)
	if len(r) <= budget {
		return s
	}
	marker := []rune(truncationMarker)
	if budget <= len(marker) {
		return truncationMarker
	}
	return truncationMarker + string(r[len(r)-(budget-len(marker)):])
}
