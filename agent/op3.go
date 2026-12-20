package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// docSendLimit is Telegram's bot `sendDocument` size limit (design D4).
const docSendLimit = 50 << 20

// documentSender is the outbound document capability; *Client implements it.
type documentSender interface {
	SendDocument(ctx context.Context, data []byte, filename string) error
}

// op3 handles the download command: send a local file to the authorized
// chat as a document, size pre-checked before reading (design D4).
func (d *dispatcher) op3(ctx context.Context, msg *Message, args string) error {
	sender, ok := d.client.(documentSender)
	if !ok {
		return fmt.Errorf("document sending is not supported by this client")
	}

	path := strings.TrimSpace(args)
	if path == "" {
		return fmt.Errorf("file path required")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("file unavailable: %w", err)
	}
	if err := checkDocSize(fi.Size()); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read failed: %w", err)
	}
	return sender.SendDocument(ctx, data, filepath.Base(path))
}

// checkDocSize is the sendDocument size guard (extracted for unit tests —
// a real >50 MB fixture is not worth creating).
func checkDocSize(size int64) error {
	if size > docSendLimit {
		return fmt.Errorf("file too large: %d bytes (limit %d)", size, docSendLimit)
	}
	return nil
}
