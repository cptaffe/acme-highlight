package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"highlight/anchor"
	"github.com/cptaffe/acme-styles/layer"
	"github.com/cptaffe/acme-styles/logger"
	"github.com/cptaffe/acme-styles/watch"
	"go.uber.org/zap"
)

const (
	highlightStyle   = "highlight"
	highlightPalette = ":highlight fg=#000000 bg=#FFFF00\n"
	contextRadius    = 32 // runes of context on each side
	shortSpanMax     = 64 // spans ≤ this: textStart = full text
	textEndLen       = 16 // runes used for textStart/textEnd of long spans
	debounceDuration = 200 * time.Millisecond
)

// winState holds mutable per-window state, owned exclusively by runWindow.
// 9P handlers communicate with it via cmdCh.
type winState struct {
	id    int
	cmdCh chan func(*winState)

	// Protected by the runWindow goroutine:
	anchors     []anchor.Anchor
	pendingAddr *[2]int // nil if not set; consumed at highlight Open
}

func newWinState(id int) *winState {
	return &winState{
		id:    id,
		cmdCh: make(chan func(*winState), 32),
	}
}

// submit enqueues fn in the window goroutine without blocking.
func (ws *winState) submit(fn func(*winState)) {
	select {
	case ws.cmdCh <- fn:
	default:
	}
}

// call enqueues fn and blocks until it completes (5 s timeout).
func (ws *winState) call(fn func(*winState)) bool {
	done := make(chan struct{})
	select {
	case ws.cmdCh <- func(ws *winState) { fn(ws); close(done) }:
	case <-time.After(5 * time.Second):
		return false
	}
	select {
	case <-done:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

// runWindow is the per-window goroutine.  It tracks anchors and syncs them
// to acme-styles.  It also serves cmdCh requests from 9P handlers.
func runWindow(ctx context.Context, ws *winState, watcher *watch.WinWatcher) {
	log := logger.L(ctx).With(zap.Int("window", ws.id))
	log.Debug("window goroutine started", zap.String("name", watcher.Name()))

	sl, err := layer.Open(ws.id, highlightStyle)
	if err != nil {
		log.Error("layer.Open failed; window will not be highlighted", zap.Error(err))
	}
	if sl != nil {
		defer sl.Delete()
	}

	timer := time.NewTimer(debounceDuration)
	timer.Stop()
	pending := false

	// The window's body and seq, as its events have built them.
	var body []byte
	var seq int

	for {
		select {
		case <-ctx.Done():
			return

		case fn, ok := <-ws.cmdCh:
			if !ok {
				return
			}
			fn(ws)
			// Any cmdCh operation may have modified anchors; schedule a sync.
			if !pending {
				timer.Reset(debounceDuration)
				pending = true
			}

		case event, ok := <-watcher.Events():
			if !ok {
				return
			}
			switch e := event.(type) {
			case watch.EditEvent:
				watch.Apply(&body, e.Edit)
				seq = e.Seq
				adjustAnchors(ws.anchors, e)
				if !pending {
					timer.Reset(debounceDuration)
					pending = true
				}
			case watch.GetEvent:
				body, seq = e.Body, e.Seq
				markAllUnresolved(ws.anchors)
				if !pending {
					timer.Reset(debounceDuration)
					pending = true
				}
			case watch.CloseEvent:
				log.Debug("window closed")
				return
			case watch.RenameEvent:
				log.Debug("window renamed", zap.String("name", e.Name))
			}

		case <-timer.C:
			pending = false
			if sl == nil {
				continue
			}
			if err := doSync(ws, sl, body, seq); err != nil {
				if errors.Is(err, layer.ErrSeqMismatch) {
					log.Debug("seq mismatch on sync, will retry")
					pending = true
					timer.Reset(debounceDuration)
				} else {
					log.Warn("doSync error", zap.Error(err))
				}
			}
		}
	}
}

// doSync re-derives context strings, resolves unresolved anchors, then writes
// the result to acme-styles.
func doSync(ws *winState, sl *layer.StyleLayer, body []byte, seq int) error {
	for i := range ws.anchors {
		a := &ws.anchors[i]
		if !a.Resolved {
			anchor.Resolve(body, a)
		}
		if a.Resolved {
			rederiveStrings(body, a)
		}
	}

	entries := buildEntries(ws.anchors)
	if len(entries) == 0 {
		sl.Clear()
		return nil
	}

	var sb strings.Builder
	sb.WriteString(highlightPalette)
	for _, e := range entries {
		fmt.Fprintf(&sb, "%d %d %s\n", e.Start, e.End-e.Start, e.Name)
	}
	return sl.WriteWithSeq(seq, sb.String())
}

// buildEntries converts resolved anchors to layer.Entry values.
func buildEntries(anchors []anchor.Anchor) []layer.Entry {
	var out []layer.Entry
	for _, a := range anchors {
		if a.Resolved && a.Q1 > a.Q0 {
			out = append(out, layer.Entry{Name: highlightStyle, Start: a.Q0, End: a.Q1})
		}
	}
	return out
}

// adjustAnchors updates Q0/Q1 positions of all resolved anchors for an edit
// (§2.1 of plan.md).
func adjustAnchors(anchors []anchor.Anchor, e watch.EditEvent) {
	op := e.Edit.Op
	q0, q1 := e.Edit.Q0, e.Edit.Q1
	for i := range anchors {
		a := &anchors[i]
		if !a.Resolved {
			continue
		}
		switch op {
		case 'I':
			n := q1 - q0 // rune count inserted
			p := q0
			if p <= a.Q0 {
				a.Q0 += n
				a.Q1 += n
			} else if a.Q0 < p && p <= a.Q1 {
				a.Q1 += n
			}
		case 'D':
			p, q := q0, q1
			length := q - p
			switch {
			case q <= a.Q0:
				a.Q0 -= length
				a.Q1 -= length
			case p >= a.Q1:
				// no change
			case p <= a.Q0 && q >= a.Q1:
				a.Resolved = false
			case p <= a.Q0 && q < a.Q1:
				a.Q0 = p
				a.Q1 -= length
			case p > a.Q0 && q >= a.Q1:
				a.Q1 = p
			default: // interior delete
				a.Q1 -= length
			}
		}
	}
}

// markAllUnresolved marks all anchors as unresolved (called on GetEvent).
func markAllUnresolved(anchors []anchor.Anchor) {
	for i := range anchors {
		anchors[i].Resolved = false
	}
}

// rederiveStrings updates the Prefix, TextStart, TextEnd, and Suffix fields
// of a resolved anchor from the current body (§2.2 of plan.md).
func rederiveStrings(body []byte, a *anchor.Anchor) {
	runes := []rune(string(body))
	q0, q1 := a.Q0, a.Q1
	if q0 < 0 || q1 > len(runes) || q0 >= q1 {
		return
	}

	ctxStart := q0 - contextRadius
	if ctxStart < 0 {
		ctxStart = 0
	}
	ctxEnd := q1 + contextRadius
	if ctxEnd > len(runes) {
		ctxEnd = len(runes)
	}

	a.Prefix = string(runes[ctxStart:q0])
	a.Suffix = string(runes[q1:ctxEnd])

	spanLen := q1 - q0
	if spanLen <= shortSpanMax {
		a.TextStart = string(runes[q0:q1])
		a.TextEnd = ""
	} else {
		a.TextStart = string(runes[q0 : q0+textEndLen])
		a.TextEnd = string(runes[q1-textEndLen : q1])
	}
}
