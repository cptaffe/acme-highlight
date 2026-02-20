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
	"fmt"
	"log"
	"os"
	"strconv"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
)

const (
	highlightName    = "highlight"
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

	acmefs, err := client.MountService("acme")
	if err != nil {
		log.Fatalf("mount acme: %v", err)
	}
	defer acmefs.Close()

	stylesfs, err := client.MountService("acme-styles")
	if err != nil {
		log.Fatalf("mount acme-styles: %v", err)
	}
	defer stylesfs.Close()

	layID, ok := layer.Find(stylesfs, id, highlightName)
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

	// Set the layer addr to the selected range.
	addrFid, err := stylesfs.Open(fmt.Sprintf("%d/layers/%d/addr", id, layID), plan9.OWRITE)
	if err != nil {
		log.Fatalf("open layer addr: %v", err)
	}
	_, err = addrFid.Write([]byte(fmt.Sprintf("%d %d", q0, q1)))
	addrFid.Close()
	if err != nil {
		log.Fatalf("write layer addr: %v", err)
	}

	// Open style — captures the addr above — and write palette only, no runs.
	// The partial flush will remove any highlight runs in [q0, q1).
	fid, err := stylesfs.Open(fmt.Sprintf("%d/layers/%d/style", id, layID), plan9.OWRITE)
	if err != nil {
		log.Fatalf("open layer style: %v", err)
	}
	fid.Write([]byte(highlightPalette)) //nolint:errcheck
	fid.Close()
}
