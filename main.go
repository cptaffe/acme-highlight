// Highlight – persistent acme event filter for selection highlighting.
//
// Usage (from an acme window): Highlight
//
// Behaviour:
//   - Opens the current window's ctl file (claims a persistent style layer).
//   - Highlights the current dot in style 7 (error / highlight colour).
//   - Adds "Unhighlight" to the window tag.
//   - Sits at the head of the event pipeline and intercepts:
//       "Highlight"   → re-highlight current dot (prevents second instance).
//       "Unhighlight" → clear our layer, splice out of tag, and exit.
//   - All other events are written back (forwarded to the next reader or acme).
package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/fhs/9fans-go/acme"
)

func main() {
	idStr := os.Getenv("WINID")
	if idStr == "" {
		log.Fatal("WINID not set")
	}
	id, err := strconv.Atoi(idStr)
	if err != nil {
		log.Fatalf("WINID invalid: %v", err)
	}

	w, err := acme.Open(id, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer w.CloseFiles()

	// Apply initial highlight.  This also opens the ctl fid (cached by the
	// acme library) which claims our style layer; all subsequent Ctl calls
	// go through the same fid → same layer.
	if err := highlight(w); err != nil {
		log.Fatal(err)
	}

	// Announce ourselves in the tag.
	if err := w.Fprintf("tag", " Unhighlight"); err != nil {
		log.Fatal(err)
	}

	// Event loop.
	for e := range w.EventChan() {
		switch {
		case isCmd(e, "Highlight"):
			// Re-highlight the new dot; consume the event (don't write back).
			highlight(w) //nolint:errcheck
		case isCmd(e, "Unhighlight"):
			// Clear our layer and exit; consume the event.
			w.Ctl("style 0") //nolint:errcheck
			removeFromTag(w, " Unhighlight")
			return
		default:
			// Pass everything else to the next reader (acme-lsp, acme, …).
			w.WriteEvent(e) //nolint:errcheck
		}
	}
}

// isCmd reports whether e is a button-3 or button-2 exec event for name.
func isCmd(e *acme.Event, name string) bool {
	return (e.C2 == 'x' || e.C2 == 'X') &&
		strings.TrimSpace(string(e.Text)) == name
}

// highlight reads dot and applies style 7 over that range.
func highlight(w *acme.Win) error {
	if err := w.Addr("dot"); err != nil {
		return fmt.Errorf("addr=dot: %w", err)
	}
	q0, q1, err := w.ReadAddr()
	if err != nil {
		return fmt.Errorf("ReadAddr: %w", err)
	}
	// Clear the previous highlight on our layer first.
	if err := w.Ctl("style 0"); err != nil {
		return err
	}
	if q0 == q1 {
		return nil // empty selection – just clear
	}
	return w.Ctl("style 7 %d %d", q0, q1-q0)
}

// removeFromTag removes the first occurrence of needle from the window tag
// using the addr/data file pair so the removal is atomic.
func removeFromTag(w *acme.Win, needle string) {
	data, err := w.ReadAll("tag")
	if err != nil {
		return
	}
	runes := []rune(string(data))
	target := []rune(needle)

	// Locate needle as a rune sequence.
	q0, q1 := -1, -1
	for i := 0; i+len(target) <= len(runes); i++ {
		match := true
		for j, r := range target {
			if runes[i+j] != r {
				match = false
				break
			}
		}
		if match {
			q0 = i
			q1 = i + len(target)
			break
		}
	}
	if q0 < 0 {
		return
	}

	if err := w.Addr("#%d,#%d", q0, q1); err != nil {
		return
	}
	w.Write("data", []byte{}) //nolint:errcheck
}
