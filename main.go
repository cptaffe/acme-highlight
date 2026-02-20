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
	"fmt"
	"log"
	"os"
	"strconv"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
)

const (
	// highlightName is the well-known layer name used by Highlight/Unhighlight.
	highlightName = "highlight"

	// highlightPalette is the palette entry written with every highlight update.
	highlightPalette = ":highlight bg=#ffff00\n"
)

func main() {
	idStr := os.Getenv("winid")
	if idStr == "" {
		log.Fatal("$winid not set")
	}
	id, err := strconv.Atoi(idStr)
	if err != nil {
		log.Fatalf("$winid invalid: %v", err)
	}

	// Mount acme to read dot.
	acmefs, err := client.MountService("acme")
	if err != nil {
		log.Fatalf("mount acme: %v", err)
	}
	defer acmefs.Close()

	// Mount acme-styles to manage the highlight layer.
	stylesfs, err := client.MountService("acme-styles")
	if err != nil {
		log.Fatalf("mount acme-styles: %v", err)
	}
	defer stylesfs.Close()

	layID, err := layer.FindOrCreate(stylesfs, id, highlightName)
	if err != nil {
		log.Fatalf("find/create highlight layer: %v", err)
	}

	if err := applyHighlight(acmefs, stylesfs, id, layID); err != nil {
		log.Fatal(err)
	}
}

// applyHighlight reads the current dot via acme and writes a highlight run
// over it via acme-styles.
func applyHighlight(acmefs *client.Fsys, stylesfs *client.Fsys, winID, layID int) error {
	q0, q1, err := layer.ReadDot(acmefs, winID)
	if err != nil {
		return err
	}
	if q0 == q1 {
		return nil // empty selection — nothing to highlight
	}

	// Write the layer addr.
	addrLayFid, err := stylesfs.Open(fmt.Sprintf("%d/layers/%d/addr", winID, layID), plan9.OWRITE)
	if err != nil {
		return fmt.Errorf("open layer addr: %w", err)
	}
	_, err = addrLayFid.Write([]byte(fmt.Sprintf("%d %d", q0, q1)))
	addrLayFid.Close()
	if err != nil {
		return fmt.Errorf("write layer addr: %w", err)
	}

	// Open the layer style — captures the addr above.
	styleFid, err := stylesfs.Open(fmt.Sprintf("%d/layers/%d/style", winID, layID), plan9.OWRITE)
	if err != nil {
		return fmt.Errorf("open layer style: %w", err)
	}
	// Delta = 0 (first run, starts at addr.q0); length = q1 - q0.
	content := fmt.Sprintf("%s0 %d %s\n", highlightPalette, q1-q0, highlightName)
	_, err = styleFid.Write([]byte(content))
	styleFid.Close()
	return err
}
