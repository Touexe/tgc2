package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

// op1TestAddr is the derived address of the manifest's first command
// (sha256("screenshot")[:16] rendered as canonical IPv6).
const op1TestAddr = "4441:146b:fe1:d5c6:845a:f126:ba5c:e600"

// op2TestAddr is the derived address of the shell command
// (sha256("shell")[:16] rendered as canonical IPv6).
const op2TestAddr = "ce63:5c4e:abff:5e4f:56db:a8fb:1e39:ca23"

// op3TestAddr and op4TestAddr are the derived addresses of the file
// transfer commands (sha256("download")[:16] and sha256("upload")[:16]).
const op3TestAddr = "68ff:63fb:82e0:e5df:ec2a:8496:bf9a:fef6"
const op4TestAddr = "ff40:85ad:1573:54dc:8ea6:7a84:8e7c:2270"

// fakeSender records SendMessage calls so tests can assert reply behavior.
type fakeSender struct {
	replies []string
	err     error
}

func (f *fakeSender) SendMessage(_ context.Context, text string) error {
	f.replies = append(f.replies, text)
	return f.err
}

func newTestDispatcher(t *testing.T, chatID int64, s *fakeSender) *dispatcher {
	t.Helper()
	old1, old2, old3, old4 := addrOp1, addrOp2, addrOp3, addrOp4
	addrOp1, addrOp2, addrOp3, addrOp4 = op1TestAddr, op2TestAddr, op3TestAddr, op4TestAddr
	t.Cleanup(func() { addrOp1, addrOp2, addrOp3, addrOp4 = old1, old2, old3, old4 })
	d, err := newDispatcher(s, chatID)
	if err != nil {
		t.Fatalf("newDispatcher: %v", err)
	}
	return d
}

func TestAuthorized(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	if !d.authorized(&Message{Chat: Chat{ID: 555123}}) {
		t.Error("message from the baked chat ID must be authorized")
	}
	if d.authorized(&Message{Chat: Chat{ID: -100999}}) {
		t.Error("message from a foreign chat must not be authorized")
	}
}

// Spec (add-file-transfer): captions are dispatched exactly like message
// text, and the handler receives the attached document via msg.Document.
func TestCaptionDispatch(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	var got *Document
	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		got = msg.Document
		if args != "C:\\dest\\file.zip" {
			t.Errorf("args = %q, want the caption path", args)
		}
		return nil
	})

	d.handle(context.Background(), &Message{
		Chat:     Chat{ID: 555123},
		Caption:  "/2001:db8::1 C:\\dest\\file.zip",
		Document: &Document{FileID: "f1", FileName: "file.zip", FileSize: 10},
	})

	if got == nil || got.FileID != "f1" {
		t.Errorf("caption did not dispatch or document not passed through: %+v", got)
	}
	if len(s.replies) != 0 {
		t.Errorf("successful caption dispatch must not reply, got: %v", s.replies)
	}
}

// Spec (add-file-transfer): a document with an empty caption gets the
// dedicated usage reply, and nothing is written.
func TestDocumentEmptyCaptionUsage(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	d.handle(context.Background(), &Message{
		Chat:     Chat{ID: 555123},
		Document: &Document{FileID: "f1", FileName: "file.zip", FileSize: 10},
	})

	if len(s.replies) != 1 || !strings.Contains(s.replies[0], "caption") {
		t.Errorf("expected caption usage reply, got: %v", s.replies)
	}
}

// Spec: message from a foreign chat is silently dropped — no command
// execution, no reply sent to that chat.
func TestHandleForeignChatSilentlyDropped(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	d.handle(context.Background(), &Message{Chat: Chat{ID: 999}, Text: "/" + op1TestAddr})
	d.handle(context.Background(), &Message{Chat: Chat{ID: 999}, Text: "hello"})
	d.handle(context.Background(), &Message{Chat: Chat{ID: 999}, Caption: "/upload C:\\x", Document: &Document{FileID: "f"}})

	if len(s.replies) != 0 {
		t.Errorf("foreign chat must be dropped silently, got replies: %v", s.replies)
	}
}

// Spec: unregistered (but well-formed) addresses also get the unknown reply.
func TestUnknownAddressReplies(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: "/2001:db8::9"})

	if len(s.replies) != 1 || !strings.Contains(s.replies[0], "unknown command") {
		t.Errorf("expected unknown-command reply, got: %v", s.replies)
	}
}

// Spec: a registered address dispatches through the registry.
func TestHandleDispatchesRegisteredCommand(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	called := ""
	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		called = "invoked args=" + args
		return nil
	})

	// Expanded form with leading zeros and full zero groups must hit the
	// same canonical key (design D2).
	d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: "/2001:0db8:0:0:0:0:0:1 hello"})

	if called != "invoked args=hello" {
		t.Errorf("registered handler not dispatched, state: %q", called)
	}
	if len(s.replies) != 0 {
		t.Errorf("successful command must not reply, got: %v", s.replies)
	}
}

// Spec: textual spelling variants normalize to the same registry entry.
func TestAddressVariantsNormalize(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	calls := 0
	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		calls++
		return nil
	})

	variants := []string{
		"/2001:db8::1",           // canonical
		"/2001:DB8::1",           // uppercase
		"/2001:0db8:0:0:0:0:0:1", // expanded with leading zero
	}
	for _, v := range variants {
		d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: v})
	}
	if calls != len(variants) {
		t.Errorf("expected %d dispatches from spelling variants, got %d", len(variants), calls)
	}
	if len(s.replies) != 0 {
		t.Errorf("variants must not trigger unknown replies, got: %v", s.replies)
	}
}

// The slot vars injected by the builder must be registered under their
// addresses.
func TestSlotRegistration(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	if _, ok := d.handlers[netip.MustParseAddr(op1TestAddr)]; !ok {
		t.Errorf("slot op1 not registered under %s", op1TestAddr)
	}
	if _, ok := d.handlers[netip.MustParseAddr(op2TestAddr)]; !ok {
		t.Errorf("slot op2 not registered under %s", op2TestAddr)
	}
}

// Spec: missing or invalid injected address fails fast, naming the slot.
func TestNewDispatcherMissingSlotFails(t *testing.T) {
	restore1, restore2 := addrOp1, addrOp2
	t.Cleanup(func() { addrOp1, addrOp2 = restore1, restore2 })

	s := &fakeSender{}

	addrOp1, addrOp2 = "", ""
	_, err := newDispatcher(s, 555123)
	if err == nil {
		t.Fatal("missing slot address must fail fast")
	}
	if !strings.Contains(err.Error(), "op1") {
		t.Errorf("error must name slot op1, got: %v", err)
	}

	addrOp1, addrOp2 = op1TestAddr, ""
	_, err = newDispatcher(s, 555123)
	if err == nil {
		t.Fatal("missing op2 slot address must fail fast")
	}
	if !strings.Contains(err.Error(), "op2") {
		t.Errorf("error must name slot op2, got: %v", err)
	}
}

// Spec: non-IPv6 tokens are unknown commands, not errors.
func TestNonAddressTokensAreUnknown(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	for _, text := range []string{"/1.2.3.4", "/fe80::1%eth0", "/not an address at all"} {
		s.replies = nil
		d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: text})
		if len(s.replies) != 1 || !strings.Contains(s.replies[0], "unknown command") {
			t.Errorf("token %q: expected single unknown-command reply, got %v", text, s.replies)
		}
	}
}

// Spec (design D9): the plaintext command name hashes to the same registry
// key as the address spelling, so both dispatch identically.
func TestPlaintextHashDispatch(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	var calls []string
	d.registerAddr(netip.MustParseAddr(op1TestAddr), func(ctx context.Context, msg *Message, args string) error {
		calls = append(calls, "op1")
		return nil
	})
	d.registerAddr(netip.MustParseAddr(op2TestAddr), func(ctx context.Context, msg *Message, args string) error {
		calls = append(calls, "op2")
		return nil
	})

	inputs := []struct {
		text string
		want string
	}{
		{"/screenshot", "op1"},                              // plaintext path
		{"/SCREENSHOT", "op1"},                              // case-insensitive (lowercased before hashing)
		{"/shell", "op2"},                                   // second command via plaintext
		{"/" + op1TestAddr, "op1"},                          // address alias still works
		{"/4441:146b:0fe1:d5c6:845a:f126:ba5c:e600", "op1"}, // address variant alias
	}
	for _, in := range inputs {
		calls = nil
		d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: in.text})
		if len(calls) != 1 || calls[0] != in.want {
			t.Errorf("input %q: dispatched %v, want [%s]", in.text, calls, in.want)
		}
	}
	if len(s.replies) != 0 {
		t.Errorf("recognized commands must not reply, got: %v", s.replies)
	}
}

// Spec: input that neither parses as a registered address nor hashes to one
// still gets the unknown-command reply.
func TestUnknownWordStillUnknown(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	for _, text := range []string{"/nonexistent", "/screenshots", "plain chatter"} {
		s.replies = nil
		d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: text})
		if len(s.replies) != 1 || !strings.Contains(s.replies[0], "unknown command") {
			t.Errorf("token %q: expected single unknown-command reply, got %v", text, s.replies)
		}
	}
}

// The startup timezone gate (add-timezone-gate) is intentionally not
// consulted by the dispatcher: it is checked once in main() before polling,
// so dispatcher behavior is unchanged regardless of any baked offset value.
func TestDispatcherDoesNotUseTimezoneGate(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	called := false
	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		called = true
		return nil
	})

	d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: "/2001:db8::1"})
	if !called {
		t.Error("dispatcher must dispatch without consulting the timezone gate")
	}
	if len(s.replies) != 0 {
		t.Errorf("successful command must not reply, got: %v", s.replies)
	}
}

// Spec: handler error produces an error reply and polling continues.
func TestHandleCommandErrorReplies(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		return context.DeadlineExceeded
	})

	d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: "/2001:db8::1"})

	if len(s.replies) != 1 {
		t.Fatalf("expected 1 error reply, got %d: %v", len(s.replies), s.replies)
	}
	if !strings.Contains(s.replies[0], "failed") {
		t.Errorf("expected error reply, got: %q", s.replies[0])
	}
}

// Spec: handler panic is recovered, an error reply is sent, and the
// dispatcher does not panic (the poll loop survives).
func TestHandlePanicRecovered(t *testing.T) {
	s := &fakeSender{}
	d := newTestDispatcher(t, 555123, s)

	d.registerAddr(netip.MustParseAddr("2001:db8::1"), func(ctx context.Context, msg *Message, args string) error {
		panic("boom")
	})

	d.handle(context.Background(), &Message{Chat: Chat{ID: 555123}, Text: "/2001:db8::1"})

	if len(s.replies) != 1 {
		t.Fatalf("expected 1 error reply after panic, got %d: %v", len(s.replies), s.replies)
	}
	if !strings.Contains(s.replies[0], "panic") {
		t.Errorf("expected panic error reply, got: %q", s.replies[0])
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		text, name, args string
	}{
		{"/2001:db8::1", "/2001:db8::1", ""},
		{"/2001:db8::1  ", "/2001:db8::1", ""},
		{"/2001:db8::1 hello world", "/2001:db8::1", "hello world"},
		{"/2001:db8::1  spaced  args ", "/2001:db8::1", "spaced  args"},
		{"plain text", "plain text", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		name, args := splitCommand(tc.text)
		if name != tc.name || args != tc.args {
			t.Errorf("splitCommand(%q) = (%q, %q), want (%q, %q)", tc.text, name, args, tc.name, tc.args)
		}
	}
}
