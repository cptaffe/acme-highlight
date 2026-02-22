// Highlight – apply a highlight style over the current dot.
//
// Usage (from an acme window): Highlight
//
// Finds or creates a layer named "highlight" in the acme-styles compositor
// for the current window and writes a single Entry covering the current
// selection.  The layer persists after this program exits; run Unhighlight
// to clear it.
package main

import (
	"log"
	"os"
	"strconv"

	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
)

const highlightName = "highlight"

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

	q0, q1, err := layer.ReadDot(acmefs, id)
	if err != nil {
		log.Fatalf("read dot: %v", err)
	}
	if q0 == q1 {
		return // empty selection — nothing to highlight
	}

	sl, err := layer.Open(id, highlightName)
	if err != nil {
		log.Fatalf("open highlight layer: %v", err)
	}

	if err := sl.Apply([]layer.Entry{{Name: highlightName, Start: q0, End: q1}}); err != nil {
		log.Fatalf("apply highlight: %v", err)
	}
}
