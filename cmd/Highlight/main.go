// Highlight – toggle a highlight over the current selection.
//
// Usage (from an acme window): Highlight
//
// Communicates with the acme-highlight 9P service to add or remove anchors.
// If the selection already has an anchor, it is removed (toggle off).
// If the selection has no anchor, one is added (toggle on).
// An empty selection is a no-op.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"strconv"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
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

	// Read dot from acme.
	acmefs, err := client.MountService("acme")
	if err != nil {
		log.Fatalf("mount acme: %v", err)
	}
	defer acmefs.Close()

	q0, q1, err := layer.ReadDot(acmefs, id)
	if err != nil {
		log.Fatalf("read dot: %v", err)
	}
	if q0 == q1 {
		return // empty selection
	}

	// Mount the acme-highlight service.
	hlfs, err := client.MountService("acme-highlight")
	if err != nil {
		log.Fatalf("mount acme-highlight: %v", err)
	}
	defer hlfs.Close()

	// Write addr to scope the highlight operation to [q0, q1).
	addrFid, err := hlfs.Open(fmt.Sprintf("%d/addr", id), plan9.OWRITE)
	if err != nil {
		log.Fatalf("open addr: %v", err)
	}
	_, err = fmt.Fprintf(addrFid, "%d %d", q0, q1)
	addrFid.Close()
	if err != nil {
		log.Fatalf("write addr: %v", err)
	}

	// Open highlight ORDWR — addr is captured at open and applies to both
	// the read (returns only anchors in [q0, q1)) and the write (splice).
	hlFid, err := hlfs.Open(fmt.Sprintf("%d/highlight", id), plan9.ORDWR)
	if err != nil {
		log.Fatalf("open highlight: %v", err)
	}
	defer hlFid.Close()

	// Read existing anchors in [q0, q1).
	existing, err := io.ReadAll(hlFid)
	if err != nil {
		log.Fatalf("read highlight: %v", err)
	}

	// Toggle: if any anchors exist, write nothing (clunk removes them).
	// If no anchors, write a positional anchor to add one.
	if len(existing) == 0 {
		// No existing anchors: add one spanning [q0, q1).
		_, err = fmt.Fprintf(hlFid, "h %d %d\n", q0, q1)
		if err != nil {
			log.Fatalf("write highlight: %v", err)
		}
	}
	// If existing != empty: write nothing; at Clunk all overlapping anchors
	// are removed and no new ones are inserted (toggle off).
}
