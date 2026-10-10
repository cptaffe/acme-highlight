package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"highlight/anchor"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/srv9p"
)

// ---- server ----

// hlServer holds all per-window state for the 9P service.
//
// The file tree mirrors the window map:
//
//	<winid>/
//	├── addr       write "q0 q1" to scope the next highlight open
//	└── highlight  anchor list
type hlServer struct {
	tree *srv9p.Tree
	uid  string

	mu      sync.RWMutex
	windows map[int]*winState
	files   map[int]*winFiles
}

// winFiles are a window's files in the tree, kept for removal.
type winFiles struct {
	dir, addr, highlight *srv9p.File
}

// hlFile is the File.Aux of every file in a window directory.
type hlFile struct {
	ft    int
	winID int
}

// File types of hlFile.
const (
	ftAddr = iota
	ftHighlight
)

func newHLServer() *hlServer {
	uid := cmp.Or(os.Getenv("USER"), "none")
	return &hlServer{
		tree:    srv9p.NewTree(uid, uid, 0555, nil),
		uid:     uid,
		windows: make(map[int]*winState),
		files:   make(map[int]*winFiles),
	}
}

func (s *hlServer) addWin(id int) *winState {
	ws := newWinState(id)
	dir, err := s.tree.Root.Create(strconv.Itoa(id), s.uid, plan9.DMDIR|0555, nil)
	if err != nil {
		// A window ID acme reused before we saw its del: keep the files.
		s.mu.Lock()
		s.windows[id] = ws
		s.mu.Unlock()
		return ws
	}
	addr, _ := dir.Create("addr", s.uid, 0222, &hlFile{ftAddr, id})
	hl, _ := dir.Create("highlight", s.uid, 0666, &hlFile{ftHighlight, id})
	s.mu.Lock()
	s.windows[id] = ws
	s.files[id] = &winFiles{dir, addr, hl}
	s.mu.Unlock()
	return ws
}

func (s *hlServer) getWin(id int) *winState {
	s.mu.RLock()
	ws := s.windows[id]
	s.mu.RUnlock()
	return ws
}

func (s *hlServer) delWin(id int) {
	s.mu.Lock()
	delete(s.windows, id)
	wf := s.files[id]
	delete(s.files, id)
	s.mu.Unlock()
	if wf != nil {
		wf.addr.Remove()
		wf.highlight.Remove()
		wf.dir.Remove()
	}
}

// ---- 9P ----

// fidAux holds per-fid state, set at open.
type fidAux struct {
	ft    int
	winID int
	rbuf  []byte // pre-built read content
	wbuf  []byte // accumulated write data
	// For highlight fids opened for write:
	openedForWrite bool
	hasAddr        bool
	addrQ0, addrQ1 int
}

// buildSrv9p constructs the srv9p.Server that implements the filesystem.
// The tree handles attach, walk, stat, and directory reads.
func (s *hlServer) buildSrv9p() *srv9p.Server {
	return &srv9p.Server{
		Tree:  s.tree,
		Open:  s.srvOpen,
		Read:  s.srvRead,
		Write: s.srvWrite,
		Clunk: s.srvClunk,
	}
}

func (s *hlServer) srvOpen(_ context.Context, fid *srv9p.Fid, mode uint8) error {
	f, ok := fid.File().Aux.(*hlFile)
	if !ok {
		return nil // a directory
	}
	a := &fidAux{ft: f.ft, winID: f.winID}
	fid.SetAux(a)
	m := mode & 3

	switch a.ft {
	case ftAddr:
		if m != plan9.OWRITE {
			return fmt.Errorf("addr is write-only")
		}

	case ftHighlight:
		ws := s.getWin(a.winID)
		if ws == nil {
			return fmt.Errorf("window gone")
		}

		// Mark as opened for write so Clunk triggers an anchor update.
		if m == plan9.OWRITE || m == plan9.ORDWR {
			a.openedForWrite = true
		}

		// Capture and clear the pending addr atomically inside the goroutine.
		if m == plan9.OWRITE || m == plan9.ORDWR {
			ws.call(func(ws *winState) {
				if ws.pendingAddr != nil {
					a.hasAddr = true
					a.addrQ0 = ws.pendingAddr[0]
					a.addrQ1 = ws.pendingAddr[1]
					ws.pendingAddr = nil
				}
			})
		}

		// Build read buffer if readable.
		if m == plan9.OREAD || m == plan9.ORDWR {
			var buf strings.Builder
			ws.call(func(ws *winState) {
				for _, anch := range ws.anchors {
					if !anch.Resolved {
						continue
					}
					// Scope to addr if set.
					if a.hasAddr {
						if anch.Q1 <= a.addrQ0 || anch.Q0 >= a.addrQ1 {
							continue
						}
					}
					buf.WriteString(anchor.Encode(anch))
					buf.WriteByte('\n')
				}
			})
			a.rbuf = []byte(buf.String())
		}
	}
	return nil
}

func (s *hlServer) srvRead(_ context.Context, fid *srv9p.Fid, data []byte, offset int64) (int, error) {
	a, ok := fid.Aux().(*fidAux)
	if !ok {
		return 0, fmt.Errorf("not readable")
	}
	return fid.ReadBytes(data, offset, a.rbuf)
}

func (s *hlServer) srvWrite(_ context.Context, fid *srv9p.Fid, data []byte, offset int64) (int, error) {
	a, ok := fid.Aux().(*fidAux)
	if !ok {
		return 0, fmt.Errorf("not writable")
	}
	n := len(data)

	switch a.ft {
	case ftAddr:
		a.wbuf = append(a.wbuf, data...)
		var q0, q1 int
		if _, err := fmt.Sscanf(strings.TrimSpace(string(a.wbuf)), "%d %d", &q0, &q1); err == nil {
			ws := s.getWin(a.winID)
			if ws != nil {
				ws.submit(func(ws *winState) {
					ws.pendingAddr = &[2]int{q0, q1}
				})
			}
		}

	case ftHighlight:
		a.wbuf = append(a.wbuf, data...)

	default:
		return 0, fmt.Errorf("not writable")
	}
	return n, nil
}

func (s *hlServer) srvClunk(fid *srv9p.Fid) {
	a, ok := fid.Aux().(*fidAux)
	if !ok || a == nil || a.ft != ftHighlight || !a.openedForWrite {
		return
	}

	ws := s.getWin(a.winID)
	if ws == nil {
		return
	}

	// Parse the written content into anchors (may be empty = clear).
	var parsed []anchor.Anchor
	for _, line := range bytes.Split(a.wbuf, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		anch, err := anchor.Decode(string(line))
		if err != nil {
			continue // skip malformed lines
		}
		// For positional writes, validate the position is within addr.
		if a.hasAddr && anch.Resolved {
			if anch.Q0 < a.addrQ0 || anch.Q1 > a.addrQ1 {
				continue // discard out-of-range positional writes
			}
		}
		parsed = append(parsed, anch)
	}

	q0, q1 := a.addrQ0, a.addrQ1
	hasAddr := a.hasAddr

	// Execute inside the window goroutine so anchors are consistently updated.
	ws.call(func(ws *winState) {
		if !hasAddr {
			// Replace entire anchor list.
			ws.anchors = parsed
		} else {
			// Splice: remove existing anchors overlapping [q0, q1).
			kept := ws.anchors[:0]
			for _, anch := range ws.anchors {
				if !anch.Resolved || anch.Q1 <= q0 || anch.Q0 >= q1 {
					kept = append(kept, anch)
				}
			}
			ws.anchors = append(kept, parsed...)
		}
	})
}
