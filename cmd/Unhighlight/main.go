// Unhighlight – clear the highlight layer for the current window.
//
// Usage (from an acme window): Unhighlight
//
// Opens the layer named "highlight" in the acme-styles compositor and
// clears all runs from it.  Exits silently if acme-styles is unreachable.
package main

import (
	"log"
	"os"
	"strconv"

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

	sl, err := layer.Open(id, highlightName)
	if err != nil {
		return // acme-styles not reachable — nothing to do
	}
	sl.Clear()
}
