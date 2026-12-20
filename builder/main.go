package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
)

// tokenRe matches the Telegram bot token shape: numeric bot id, colon,
// then a long alphanumeric-ish secret.
var tokenRe = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{30,}$`)

// defaultTimezone is the -timezone default: the target zone the agent must
// run in, baked as a fixed UTC offset (design D1 of add-timezone-gate).
const defaultTimezone = "Asia/Phnom_Penh"

// options is the builder's flag surface.
type options struct {
	token     string
	chatID    string
	timezone  string
	out       string
	obfuscate bool
}

func main() {
	opts, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "builder:", err)
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}

	mode, err := build(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "builder:", err)
		os.Exit(1)
	}

	fmt.Printf("builder: wrote %s (%s build)\n", opts.out, mode)

	// Operator-facing command list (design D8): copy one of these into
	// Telegram to invoke the matching command.
	lines, err := commandLines()
	if err != nil {
		fmt.Fprintln(os.Stderr, "builder:", err)
		os.Exit(1)
	}
	fmt.Println("commands:")
	for _, line := range lines {
		fmt.Println(line)
	}
}

// parseArgs parses and validates the flag set, failing fast before any
// compilation (design D6).
func parseArgs(args []string) (options, error) {
	fs := flag.NewFlagSet("builder", flag.ContinueOnError)
	opts := options{}
	fs.StringVar(&opts.token, "token", "", "Telegram bot token from @BotFather (required)")
	fs.StringVar(&opts.chatID, "chat-id", "", "authorized Telegram chat ID, numeric (required)")
	fs.StringVar(&opts.timezone, "timezone", defaultTimezone, "target IANA zone name or fixed UTC offset spelling, e.g. Asia/Phnom_Penh or UTC+7 (required)")
	fs.StringVar(&opts.out, "out", "./agent.exe", "output path for the agent binary")
	fs.BoolVar(&opts.obfuscate, "obfuscate", false, "compile via garble: obfuscated symbols, encrypted literals, no build info")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	if err := validate(opts); err != nil {
		return opts, err
	}
	return opts, nil
}

func validate(opts options) error {
	if opts.token == "" {
		return fmt.Errorf("-token is required")
	}
	if opts.chatID == "" {
		return fmt.Errorf("-chat-id is required")
	}
	if !tokenRe.MatchString(opts.token) {
		return fmt.Errorf("-token is malformed: expected format <bot-id>:<secret>, e.g. 123456:ABC-DEF...")
	}
	if _, err := strconv.ParseInt(opts.chatID, 10, 64); err != nil {
		return fmt.Errorf("-chat-id must be an integer, got %q", opts.chatID)
	}
	if opts.timezone == "" {
		return fmt.Errorf("-timezone must not be empty")
	}
	if _, err := resolveTimezone(opts.timezone); err != nil {
		return fmt.Errorf("-timezone %q: %w", opts.timezone, err)
	}
	return nil
}

const usage = `usage: builder -token <bot token> -chat-id <chat id> [-timezone <zone>] [-out path] [-obfuscate]

Compiles ./agent with the bot token, authorized chat ID and a fixed
target UTC offset baked in (see design D1). Run from the repository
root.

-timezone is the zone the agent must run in: an IANA zone name whose
UTC offset never changes (default: Asia/Phnom_Penh, UTC+7) or a fixed
UTC offset spelling such as UTC+7, UTC-5 or UTC+5:30. DST-observing
zones are rejected.
-obfuscate builds via garble (obfuscated symbols, encrypted literals,
no build info) for distribution; plain builds remain for debugging.`
