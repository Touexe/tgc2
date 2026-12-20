package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"net/netip"
	"strings"
)

// Handler executes a command for a message from the authorized chat.
type Handler func(ctx context.Context, msg *Message, args string) error

// sender is the reply channel a dispatcher needs. *Client implements it;
// kept as an interface so dispatch behavior is unit-testable.
type sender interface {
	SendMessage(ctx context.Context, text string) error
}

// Command slot addresses, injected by the builder via -ldflags -X (design
// D3: the agent never knows plaintext names or the derivation).
// Convention: manifest slot "opN" -> var "addrOpN".
var (
	addrOp1 string
	addrOp2 string
	addrOp3 string
	addrOp4 string
)

// dispatcher routes messages from the authorized chat to registered
// handlers, keyed by canonical IPv6 command address (design D2). netip.Addr
// is comparable and canonical, so any textual IPv6 spelling resolves to the
// same key.
type dispatcher struct {
	client   sender
	chatID   int64
	handlers map[netip.Addr]Handler
}

func newDispatcher(client sender, chatID int64) (*dispatcher, error) {
	d := &dispatcher{client: client, chatID: chatID, handlers: map[netip.Addr]Handler{}}
	slots := []struct {
		name string
		raw  string
		h    Handler
	}{
		{"op1", addrOp1, d.op1},
		{"op2", addrOp2, d.op2},
		{"op3", addrOp3, d.op3},
		{"op4", addrOp4, d.op4},
	}
	for _, s := range slots {
		addr, err := parseSlotAddress(s.name, s.raw)
		if err != nil {
			return nil, err
		}
		d.registerAddr(addr, s.h)
	}
	return d, nil
}

// parseSlotAddress validates one builder-injected slot address, failing
// fast with the slot named (design D4).
func parseSlotAddress(slot, raw string) (netip.Addr, error) {
	if raw == "" {
		return netip.Addr{}, fmt.Errorf("no address injected for command slot %s — build the agent with the builder", slot)
	}
	a, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("slot %s: invalid injected address %q", slot, raw)
	}
	if !a.Is6() || a.Zone() != "" {
		return netip.Addr{}, fmt.Errorf("slot %s: injected address %q is not a plain IPv6 address", slot, raw)
	}
	return a, nil
}

// validateSlots checks every builder-injected command slot address without
// registering handlers. main uses this before the timezone gate so a binary
// built without the builder fails loudly (logged) rather than refusing
// silently (design D3: configuration errors stay loud).
func validateSlots() error {
	slots := []struct {
		name string
		raw  string
	}{
		{"op1", addrOp1},
		{"op2", addrOp2},
		{"op3", addrOp3},
		{"op4", addrOp4},
	}
	for _, s := range slots {
		if _, err := parseSlotAddress(s.name, s.raw); err != nil {
			return err
		}
	}
	return nil
}

// registerAddr adds a command handler under its derived IPv6 address. New
// commands are added by calling registerAddr — no restructuring of the poll
// loop.
func (d *dispatcher) registerAddr(addr netip.Addr, h Handler) {
	d.handlers[addr] = h
}

// authorized implements the chat-ID whitelist (design D7): the baked-in
// chat ID is the only real access control, checked before any parsing or
// dispatch.
func (d *dispatcher) authorized(msg *Message) bool {
	return msg.Chat.ID == d.chatID
}

// handle processes one message: whitelist gate, IPv6 token parse, dispatch
// with panic recovery, and error replies (design D4: reply rather than stay
// silent — silence is indistinguishable from a dead agent).
func (d *dispatcher) handle(ctx context.Context, msg *Message) {
	if !d.authorized(msg) {
		// Foreign chat: silent drop, no reply, no logging chatter.
		return
	}

	// A document with no caption has nothing to dispatch; give it a
	// dedicated usage reply instead of the generic empty-token one
	// (design D1 of add-file-transfer).
	if msg.Document != nil && strings.TrimSpace(msg.Text) == "" && strings.TrimSpace(msg.Caption) == "" {
		d.replyError(ctx, "usage: put the destination path in the caption of the attached file")
		return
	}

	text := strings.TrimSpace(msg.Text)
	if text == "" {
		// Captions are dispatched exactly like message text (design D1 of
		// add-file-transfer) — the handler receives the document via
		// msg.Document.
		text = strings.TrimSpace(msg.Caption)
	}
	name, args := splitCommand(text)

	defer func() {
		if r := recover(); r != nil {
			log.Printf("agent: panic in %q: %v", name, r)
			d.replyError(ctx, fmt.Sprintf("internal error: panic in %s", name))
		}
	}()

	addr, ok := parseCommandToken(name)
	if !ok {
		// D9: hash-and-compare — the token may be the plaintext command
		// name; hashing it lands on the same registry key as the address
		// spelling, and the agent never needs to store the word.
		addr, ok = hashCommandToken(name)
	}
	if !ok {
		d.replyError(ctx, fmt.Sprintf("unknown command: %s", name))
		return
	}

	h, ok := d.handlers[addr]
	if !ok {
		d.replyError(ctx, fmt.Sprintf("unknown command: %s", name))
		return
	}

	if err := h(ctx, msg, args); err != nil {
		log.Printf("agent: %s: %v", name, err)
		d.replyError(ctx, fmt.Sprintf("%s failed: %v", name, err))
	}
}

// parseCommandToken recognizes a command token as a slash-prefixed IPv6
// address literal (design D2). netip canonicalizes on parse, so case,
// leading zeros, and :: compression variants all resolve to the same Addr.
func parseCommandToken(token string) (netip.Addr, bool) {
	if !strings.HasPrefix(token, "/") {
		return netip.Addr{}, false
	}
	a, err := netip.ParseAddr(strings.TrimPrefix(token, "/"))
	if err != nil || !a.Is6() || a.Zone() != "" {
		return netip.Addr{}, false
	}
	return a, true
}

// hashCommandToken implements the plaintext input path (design D9): a
// slash-prefixed token that is not an address literal is lowercased,
// trimmed, and hashed exactly the way the builder derives addresses
// (sha256[:16]) — so typing /screenshot resolves to the same registry key
// as the opaque address, while the word itself is never stored in the
// binary.
func hashCommandToken(token string) (netip.Addr, bool) {
	if !strings.HasPrefix(token, "/") {
		return netip.Addr{}, false
	}
	raw := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(token, "/")))
	if raw == "" {
		return netip.Addr{}, false
	}
	sum := sha256.Sum256([]byte(raw))
	var b [16]byte
	copy(b[:], sum[:16])
	return netip.AddrFrom16(b), true
}

func (d *dispatcher) replyError(ctx context.Context, text string) {
	if err := d.client.SendMessage(ctx, text); err != nil {
		log.Printf("agent: sending error reply: %v", err)
	}
}

// splitCommand splits "/cmd arg1 arg2" into "/cmd" and "arg1 arg2".
// Anything that is not slash-prefixed is treated as a whole (unknown) command.
func splitCommand(text string) (name, args string) {
	if text == "" {
		return "", ""
	}
	if !strings.HasPrefix(text, "/") {
		return text, ""
	}
	rest := strings.TrimPrefix(text, "/")
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		return "/" + rest[:i], strings.TrimSpace(rest[i+1:])
	}
	return "/" + rest, ""
}
