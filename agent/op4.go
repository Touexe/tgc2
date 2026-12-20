package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// fileFetcher is the inbound file capability; *Client implements it.
type fileFetcher interface {
	GetFile(ctx context.Context, fileID string) (File, error)
	FetchFile(ctx context.Context, filePath string) ([]byte, error)
}

// op4 handles the upload command: the attached document (msg.Document) is
// fetched from Telegram and written to the destination given as args — or,
// when absent, to the document's original base filename in the agent's
// working directory (design D3). Parent directories are created; existing
// destinations are overwritten and the overwrite is reported.
func (d *dispatcher) op4(ctx context.Context, msg *Message, args string) error {
	if msg.Document == nil {
		return fmt.Errorf("no document attached — attach a file and put this command in its caption")
	}
	fetcher, ok := d.client.(fileFetcher)
	if !ok {
		return fmt.Errorf("file fetching is not supported by this client")
	}

	doc := msg.Document
	if doc.FileSize > fetchLimit {
		return fmt.Errorf("file too large: %d bytes (limit %d)", doc.FileSize, fetchLimit)
	}

	dest, err := resolveDest(args, doc.FileName)
	if err != nil {
		return err
	}

	f, err := fetcher.GetFile(ctx, doc.FileID)
	if err != nil {
		return fmt.Errorf("file metadata failed: %w", err)
	}
	data, err := fetcher.FetchFile(ctx, f.FilePath)
	if err != nil {
		return fmt.Errorf("file fetch failed: %w", err)
	}

	if dir := filepath.Dir(dest); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating directory failed: %w", err)
		}
	}
	existed := false
	if _, err := os.Stat(dest); err == nil {
		existed = true
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return fmt.Errorf("write failed: %w", err)
	}

	summary := fmt.Sprintf("saved %d bytes to %s", len(data), dest)
	if existed {
		summary += " (overwrote existing file)"
	}
	return d.client.SendMessage(ctx, summary)
}

// resolveDest resolves the destination path for an incoming document: an
// explicit argument wins; otherwise the document's original filename —
// sanitized to a bare base name, no directory components from Telegram —
// in the agent's working directory (design D3).
func resolveDest(args, remoteName string) (string, error) {
	dest := strings.TrimSpace(args)
	if dest != "" {
		return dest, nil
	}
	base := filepath.Base(filepath.FromSlash(strings.ReplaceAll(remoteName, "\\", "/")))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", fmt.Errorf("no destination given and the document has no usable filename")
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("working directory unavailable: %w", err)
	}
	return filepath.Join(wd, base), nil
}
