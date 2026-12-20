package main

import (
	"crypto/sha256"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// commandDef is one entry of the command manifest — the single source of
// truth for which commands exist (design D3). The plaintext name lives only
// here and in builder output; the agent binary never sees it.
type commandDef struct {
	Name     string   // plaintext, operator-side only
	Slot     string   // opaque handler slot, e.g. "op1"
	Synonyms []string // banned words for the binary scan (design D7)
}

// manifest is the command catalog. Adding a future command (e.g. shell) is
// one entry here plus a neutral handler slot in the agent.
var manifest = []commandDef{
	{
		Name:     "screenshot",
		Slot:     "op1",
		Synonyms: []string{"screenshot", "screen", "capture", "printscreen"},
	},
	{
		Name:     "shell",
		Slot:     "op2",
		Synonyms: []string{"shell", "powershell", "terminal"},
	},
	{
		Name:     "download",
		Slot:     "op3",
		Synonyms: []string{},
	},
	{
		Name:     "upload",
		Slot:     "op4",
		Synonyms: []string{},
	},
}

// binaryAllowlist holds toolchain symbols that unavoidably contain banned
// substrings (design D7, empirically seeded):
//   - captureStack: runtime's mprof.go stack capture, in every binary
//   - execwait: os/exec's "set GODEBUG=execwait=2 to capture stacks" message
//   - shell32: syscall's shell32.dll reference, in every Windows binary
//   - processhello: crypto/tls's processHelloRetryRequest ("proces-sHell-o")
var binaryAllowlist = []string{"capturestack", "execwait", "shell32", "processhello"}

// slotRe constrains manifest slots so the agent var/handler/file naming
// convention (design D3) stays mechanical.
var slotRe = regexp.MustCompile(`^op[0-9]+$`)

// validateManifest enforces uniqueness, the slot naming convention, and
// that no two command names derive the same address (defensive 128-bit
// collision check; design D9).
func validateManifest(defs []commandDef) error {
	names := map[string]bool{}
	slots := map[string]bool{}
	for _, def := range defs {
		if def.Name == "" || def.Slot == "" {
			return fmt.Errorf("manifest entry is missing a name or slot")
		}
		if !slotRe.MatchString(def.Slot) {
			return fmt.Errorf("manifest slot %q does not match the op<N> convention", def.Slot)
		}
		if names[def.Name] {
			return fmt.Errorf("duplicate manifest name %q", def.Name)
		}
		if slots[def.Slot] {
			return fmt.Errorf("duplicate manifest slot %q", def.Slot)
		}
		names[def.Name] = true
		slots[def.Slot] = true
	}
	if _, err := addressCollisions(defs, deriveAddress); err != nil {
		return err
	}
	return nil
}

// addressCollisions fails when two manifest names derive the same command
// address. The derive function is a parameter so the collision branch is
// unit-testable (real SHA-256 collisions are not constructible).
func addressCollisions(defs []commandDef, derive func(string) (string, error)) (string, error) {
	seen := map[string]string{} // derived address -> plaintext name
	for _, def := range defs {
		addr, err := derive(def.Name)
		if err != nil {
			return "", fmt.Errorf("deriving address for %q: %w", def.Name, err)
		}
		if prev, dup := seen[addr]; dup {
			return "", fmt.Errorf("manifest commands %q and %q derive the same address %s — rename one of them", prev, def.Name, addr)
		}
		seen[addr] = def.Name
	}
	return "", nil
}

// deriveAddress maps a plaintext command name to its opaque IPv6 command
// address (design D1): first 16 bytes of SHA-256 of the lowercase name,
// rendered as canonical IPv6 text.
func deriveAddress(name string) (string, error) {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(name))))
	var b [16]byte
	copy(b[:], sum[:16])
	return netip.AddrFrom16(b).String(), nil
}

// slotVar maps a manifest slot to the agent's package-level variable name
// that the address is injected into via -ldflags -X (design D3):
// slot "op1" -> agent var "addrOp1".
func slotVar(slot string) string {
	return "addr" + strings.ToUpper(slot[:1]) + slot[1:]
}

// commandLines renders the operator-facing command list (design D8): each
// derived address paired with its plaintext name.
func commandLines() ([]string, error) {
	var lines []string
	for _, def := range manifest {
		addr, err := deriveAddress(def.Name)
		if err != nil {
			return nil, fmt.Errorf("deriving address for %q: %w", def.Name, err)
		}
		lines = append(lines, fmt.Sprintf("  /%s  %s", addr, def.Name))
	}
	return lines, nil
}
