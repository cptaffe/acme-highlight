// Highlight – toggle a highlight style over the current dot.
//
// Usage (from an acme window): Highlight
//
// Finds or creates a layer named "highlight" in the acme-styles compositor
// for the current window, then inverts the highlight state within the current
// selection: already-highlighted text is unhighlighted, and unhighlighted
// text is highlighted.  Runs outside the selection are left unchanged.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/client"
	"github.com/cptaffe/acme-styles/layer"
)

const (
	highlightName    = "highlight"
	highlightPalette = ":highlight fg=#000000 bg=#FFFF00\n" // same as ~/lib/acme/styles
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

	q0, q1, err := layer.ReadDot(acmefs, id)
	if err != nil {
		log.Fatalf("read dot: %v", err)
	}
	if q0 == q1 {
		return // empty selection — nothing to toggle
	}

	sl, err := layer.Open(id, highlightName)
	if err != nil {
		log.Fatalf("open highlight layer: %v", err)
	}

	current, err := readEntries(sl)
	if err != nil {
		log.Fatalf("read layer entries: %v", err)
	}

	if err := write(sl, toggle(current, q0, q1)); err != nil {
		log.Fatalf("apply highlight: %v", err)
	}
}

// readEntries reads the current runs from the layer's style file.
func readEntries(sl *layer.StyleLayer) ([]layer.Entry, error) {
	fs, err := client.MountService("acme-styles")
	if err != nil {
		return nil, fmt.Errorf("mount acme-styles: %w", err)
	}
	defer fs.Close()

	fid, err := fs.Open(fmt.Sprintf("%d/layers/%d/style", sl.WinID, sl.LayerID), plan9.OREAD)
	if err != nil {
		return nil, fmt.Errorf("open layer style: %w", err)
	}
	data, err := io.ReadAll(fid)
	fid.Close()
	if err != nil {
		return nil, fmt.Errorf("read layer style: %w", err)
	}

	var entries []layer.Entry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ':' || line[0] == '#' {
			continue // palette line or comment
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		start, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		length, err := strconv.Atoi(fields[1])
		if err != nil || length <= 0 {
			continue
		}
		entries = append(entries, layer.Entry{Name: fields[2], Start: start, End: start + length})
	}
	return entries, nil
}

// write sends entries to the layer with the inline palette definition so the
// compositor knows how to colour the runs.  An empty entry list clears the
// layer instead of sending a palette-only write.
func write(sl *layer.StyleLayer, entries []layer.Entry) error {
	if len(entries) == 0 {
		sl.Clear()
		return nil
	}
	var sb strings.Builder
	sb.WriteString(highlightPalette)
	for _, e := range entries {
		fmt.Fprintf(&sb, "%d %d %s\n", e.Start, e.End-e.Start, e.Name)
	}
	return sl.Write(sb.String())
}

// toggle computes the symmetric difference of current with the interval
// [q0, q1): runs inside the selection are inverted (highlighted→unhighlighted
// and vice versa) while runs outside the selection are left unchanged.
func toggle(current []layer.Entry, q0, q1 int) []layer.Entry {
	var outside []layer.Entry
	var insideHL []layer.Entry

	for _, e := range current {
		if e.End <= q0 || e.Start >= q1 {
			// Entirely outside the selection: keep as-is.
			outside = append(outside, e)
			continue
		}
		// Preserve any portion of e that falls outside [q0, q1).
		if e.Start < q0 {
			outside = append(outside, layer.Entry{Name: e.Name, Start: e.Start, End: q0})
		}
		if e.End > q1 {
			outside = append(outside, layer.Entry{Name: e.Name, Start: q1, End: e.End})
		}
		// Collect the portion of e that falls inside [q0, q1).
		start, end := e.Start, e.End
		if start < q0 {
			start = q0
		}
		if end > q1 {
			end = q1
		}
		insideHL = append(insideHL, layer.Entry{Name: e.Name, Start: start, End: end})
	}

	// New runs inside the selection are the complement of insideHL within [q0, q1).
	return append(outside, complement(insideHL, q0, q1)...)
}

// complement returns the gaps between highlighted spans within [q0, q1),
// each tagged with highlightName.
func complement(highlighted []layer.Entry, q0, q1 int) []layer.Entry {
	sort.Slice(highlighted, func(i, j int) bool { return highlighted[i].Start < highlighted[j].Start })
	var result []layer.Entry
	cursor := q0
	for _, h := range highlighted {
		if cursor < h.Start {
			result = append(result, layer.Entry{Name: highlightName, Start: cursor, End: h.Start})
		}
		if h.End > cursor {
			cursor = h.End
		}
	}
	if cursor < q1 {
		result = append(result, layer.Entry{Name: highlightName, Start: cursor, End: q1})
	}
	return result
}
