package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"
)

// Configuration baked in at build time by the builder via
//
//	go build -ldflags "-X main.agentToken=<token> -X main.agentChatID=<id>
//	                   -X main.agentUTCOffset=<seconds>"
//
// NOTE: plain package-level string vars are required — the Go linker's -X
// does not support struct fields (empirically verified, design D1).
var (
	agentToken     string
	agentChatID    string
	agentUTCOffset string
)

const (
	// longPollSeconds is the getUpdates server-side long-poll timeout.
	longPollSeconds = 30
	// retryDelay is the pause between polls after a transient failure
	// (design D4: log, sleep, retry — never exit).
	retryDelay = 5 * time.Second
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	chatID, targetOffset, err := startupConfig()
	if err != nil {
		log.Fatalf("agent: %v", err)
	}

	// Slot validation happens before the timezone gate so a binary built
	// without the builder reports its configuration error loudly rather
	// than refusing silently (design D3).
	if err := validateSlots(); err != nil {
		log.Fatalf("agent: %v", err)
	}

	// Timezone gate (design D3, add-timezone-gate): one check at startup,
	// before any client construction, log line or Telegram traffic. On
	// mismatch the agent refuses silently with status 1.
	if !timezoneAllows(time.Now(), targetOffset) {
		os.Exit(1)
	}

	client := NewClient(agentToken, chatID)
	d, err := newDispatcher(client, chatID)
	if err != nil {
		log.Fatalf("agent: %v", err)
	}

	log.Printf("agent: polling for commands (chat %d)", chatID)
	runPollLoop(context.Background(), client, d)
}

// startupConfig validates the baked-in configuration, failing fast with a
// clear message when the binary was not built by the builder.
func startupConfig() (int64, int, error) {
	if agentToken == "" {
		return 0, 0, fmt.Errorf("no bot token baked in — build the agent with the builder (-token/-chat-id)")
	}
	if agentChatID == "" {
		return 0, 0, fmt.Errorf("no chat ID baked in — build the agent with the builder (-token/-chat-id)")
	}
	chatID, err := strconv.ParseInt(agentChatID, 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("baked chat ID %q is not an integer", agentChatID)
	}
	targetOffset, err := parseTargetOffset(agentUTCOffset)
	if err != nil {
		return 0, 0, err
	}
	return chatID, targetOffset, nil
}

// runPollLoop is the agent's main loop (designs D3, D4, D7):
//
//	getUpdates -> for each update: confirm offset to Telegram BEFORE
//	dispatching (at-most-once across restarts) -> whitelist check ->
//	dispatch.
//
// Transient errors are logged and retried; the loop never exits on them.
func runPollLoop(ctx context.Context, client *Client, d *dispatcher) {
	offset := int64(0)
	for {
		updates, err := client.GetUpdates(ctx, offset, longPollSeconds)
		if err != nil {
			log.Printf("agent: getUpdates: %v (retrying in %s)", err, retryDelay)
			sleep(ctx, retryDelay)
			continue
		}

		retrySameBatch := false
		for _, u := range updates {
			// D3: confirm the update to Telegram before executing it.
			// If the confirm itself fails, do not dispatch — re-poll with
			// the old offset and receive the same update again.
			if err := client.Confirm(ctx, u.UpdateID+1); err != nil {
				log.Printf("agent: confirm update %d: %v (retrying in %s)", u.UpdateID, err, retryDelay)
				retrySameBatch = true
				break
			}
			offset = u.UpdateID + 1

			if u.Message == nil {
				continue // non-message update types are ignored in stage 1
			}
			d.handle(ctx, u.Message)
		}
		if retrySameBatch {
			sleep(ctx, retryDelay)
		}
	}
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
