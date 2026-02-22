// Highlight – apply a highlight style over the current dot.
//
// Usage (from an acme window): Highlight
//
// Finds or creates a layer named "highlight" in the acme-styles compositor
// for the current window, sets its addr to the current dot, and writes a
// yellow-background palette entry + a single run covering the selection.
// The layer persists after this program exits; run Unhighlight to clear it.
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

	sl, err := layer.Open(id, highlightName)
	if err != nil {
		log.Fatalf("open layer: %v", err)
	}
	// Do not delete the layer on exit; the highlight persists intentionally.

	if err := applyHighlight(acmefs, sl, id); err != nil {
		log.Fatal(err)
	}
}

// applyHighlight reads the current dot via acme and writes a highlight run
// over it via acme-styles.
func applyHighlight(acmefs *client.Fsys, sl *layer.StyleLayer, winID int) error {
	q0, q1, err := layer.ReadDot(acmefs, winID)
	if err != nil {
		return err
	}
	if q0 == q1 {
		return nil // empty selection — nothing to highlight
	}
	runs := []style.StyleRun{{Name: highlightName, Start: 0, End: q1 - q0}}
	return sl.WriteAt(q0, q1, style.Format(highlightPalette, runs))
}
