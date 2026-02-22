// Unhighlight – clear the highlight over the current dot.
//
// Usage (from an acme window): Unhighlight
//
// Finds the layer named "highlight" in the acme-styles compositor, writes
// the current dot range to its addr, then writes a palette-only (no runs)
// style to clear any highlight within that range.  Highlight runs outside
// the current selection are left unchanged.
// Exits silently if no highlight layer exists for the window.
package main

import (
	"log"
	"os"
	"strconv"

	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
	"github.com/cptaffe/acme-styles/style"
)

const highlightName = "highlight"

var highlightPalette = []style.PaletteEntry{{Name: highlightName, BG: "#ffff00"}}

func main() {
	idStr := os.Getenv("winid")
	if idStr == "" {
		log.Fatal("$winid not set")
	}
	id, err := strconv.Atoi(idStr)
	if err != nil {
		log.Fatalf("$winid invalid: %v", err)
	}

	acmefs, err := client.MountService("acme")
	if err != nil {
		log.Fatalf("mount acme: %v", err)
	}
	defer acmefs.Close()

	sl, ok := layer.FindLayer(id, highlightName)
	if !ok {
		return // no highlight layer — nothing to do
	}

	q0, q1, err := layer.ReadDot(acmefs, id)
	if err != nil {
		log.Fatalf("read dot: %v", err)
	}
	if q0 == q1 {
		return // empty selection — nothing to clear
	}

	// Write palette only (no runs) at addr — the compositor removes any
	// highlight runs in [q0, q1) while leaving runs outside that range intact.
	if err := sl.WriteAt(q0, q1, style.Format(highlightPalette, nil)); err != nil {
		log.Fatalf("clear highlight: %v", err)
	}
}
