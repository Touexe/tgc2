package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocClient implements sender + documentSender + fileFetcher so op3/op4
// can be exercised without a real Telegram connection.
type fakeDocClient struct {
	replies  []string
	sentName string
	sentData []byte
	doc      File
	fetched  []byte
	getCalls int
}

func (f *fakeDocClient) SendMessage(_ context.Context, text string) error {
	f.replies = append(f.replies, text)
	return nil
}

func (f *fakeDocClient) SendDocument(_ context.Context, data []byte, filename string) error {
	f.sentData = data
	f.sentName = filename
	return nil
}

func (f *fakeDocClient) GetFile(_ context.Context, _ string) (File, error) {
	f.getCalls++
	return f.doc, nil
}

func (f *fakeDocClient) FetchFile(_ context.Context, _ string) ([]byte, error) {
	return f.fetched, nil
}

func newTransferDispatcher(t *testing.T, chatID int64, c *fakeDocClient) *dispatcher {
	t.Helper()
	old1, old2, old3, old4 := addrOp1, addrOp2, addrOp3, addrOp4
	addrOp1, addrOp2, addrOp3, addrOp4 = op1TestAddr, op2TestAddr, op3TestAddr, op4TestAddr
	t.Cleanup(func() { addrOp1, addrOp2, addrOp3, addrOp4 = old1, old2, old3, old4 })
	d, err := newDispatcher(c, chatID)
	if err != nil {
		t.Fatalf("newDispatcher: %v", err)
	}
	return d
}

// Spec: /download sends an existing in-limit file as a document.
func TestOp3SendsFile(t *testing.T) {
	content := []byte("file contents here")
	path := filepath.Join(t.TempDir(), "report.zip")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	c := &fakeDocClient{}
	d := newTransferDispatcher(t, 555123, c)

	if err := d.op3(context.Background(), &Message{Chat: Chat{ID: 555123}}, path); err != nil {
		t.Fatalf("op3: %v", err)
	}
	if string(c.sentData) != string(content) {
		t.Errorf("sent data mismatch: %q", c.sentData)
	}
	if c.sentName != "report.zip" {
		t.Errorf("sent filename = %q, want report.zip", c.sentName)
	}
}

// Spec: missing file is reported, no document sent.
func TestOp3MissingFile(t *testing.T) {
	c := &fakeDocClient{}
	d := newTransferDispatcher(t, 555123, c)

	err := d.op3(context.Background(), &Message{Chat: Chat{ID: 555123}}, filepath.Join(t.TempDir(), "nope.txt"))
	if err == nil {
		t.Fatal("missing file must error")
	}
	if !strings.Contains(err.Error(), "file unavailable") {
		t.Errorf("unexpected error: %v", err)
	}
	if c.sentData != nil {
		t.Error("no document must be sent on error")
	}
}

// The size guard refuses over-limit sizes before any read.
func TestCheckDocSize(t *testing.T) {
	if err := checkDocSize(docSendLimit); err != nil {
		t.Errorf("at-limit size must pass: %v", err)
	}
	err := checkDocSize(docSendLimit + 1)
	if err == nil || !strings.Contains(err.Error(), "file too large") {
		t.Errorf("over-limit size must be refused, got: %v", err)
	}
}

// Spec: /upload with explicit destination fetches and saves.
func TestOp4SavesToDest(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "sub", "out.bin") // parent missing -> MkdirAll

	c := &fakeDocClient{doc: File{FileID: "f1", FilePath: "docs/f1"}, fetched: []byte("payload")}
	d := newTransferDispatcher(t, 555123, c)

	msg := &Message{
		Chat:     Chat{ID: 555123},
		Caption:  "/upload " + dest,
		Document: &Document{FileID: "f1", FileName: "original.bin", FileSize: 7},
	}
	if err := d.op4(context.Background(), msg, dest); err != nil {
		t.Fatalf("op4: %v", err)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("file not written: %v", err)
	}
	if string(got) != "payload" {
		t.Errorf("written content = %q", got)
	}
	if len(c.replies) != 1 || !strings.Contains(c.replies[0], "saved 7 bytes to") {
		t.Errorf("expected saved confirmation, got: %v", c.replies)
	}
}

// Spec: overwrite is reported in the reply.
func TestOp4OverwriteReported(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out.bin")
	if err := os.WriteFile(dest, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := &fakeDocClient{doc: File{FileID: "f1", FilePath: "docs/f1"}, fetched: []byte("new")}
	d := newTransferDispatcher(t, 555123, c)

	if err := d.op4(context.Background(), &Message{Chat: Chat{ID: 555123}, Document: &Document{FileID: "f1"}}, dest); err != nil {
		t.Fatalf("op4: %v", err)
	}
	if len(c.replies) != 1 || !strings.Contains(c.replies[0], "overwrote existing file") {
		t.Errorf("expected overwrite report, got: %v", c.replies)
	}
}

// Spec: oversized declared size is refused before fetching.
func TestOp4TooLarge(t *testing.T) {
	c := &fakeDocClient{doc: File{FileID: "f1", FilePath: "docs/f1"}}
	d := newTransferDispatcher(t, 555123, c)

	err := d.op4(context.Background(), &Message{Chat: Chat{ID: 555123}, Document: &Document{FileID: "f1", FileSize: fetchLimit + 1}}, "x.bin")
	if err == nil || !strings.Contains(err.Error(), "file too large") {
		t.Errorf("expected size refusal, got: %v", err)
	}
	if c.getCalls != 0 {
		t.Error("getFile must not be called for oversized documents")
	}
}

// Design D3: destination resolution — explicit wins, default is the
// sanitized base filename in the working directory.
func TestResolveDest(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	got, err := resolveDest("C:\\explicit\\path.bin", "ignored.zip")
	if err != nil || got != "C:\\explicit\\path.bin" {
		t.Errorf("explicit dest = %q (err %v)", got, err)
	}

	got, err = resolveDest("", "docs\\sub\\report.zip")
	if err != nil {
		t.Fatalf("default dest: %v", err)
	}
	if got != filepath.Join(wd, "report.zip") {
		t.Errorf("default dest = %q, want %q", got, filepath.Join(wd, "report.zip"))
	}

	if _, err = resolveDest("", ""); err == nil {
		t.Error("no dest and no usable filename must error")
	}
}
