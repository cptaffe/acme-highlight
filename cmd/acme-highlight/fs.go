package main

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"9fans.net/go/plan9"
	"9fans.net/go/plan9/srv9p"
	"highlight/anchor"
)

// File-type constants encoded into Qid.Path.
const (
	ftRoot      = 0
	ftWinDir    = 1
	ftAddr      = 2
	ftHighlight = 3
)

func makePath(ft, winID int) uint64 {
	return (uint64(ft) << 48) | uint64(winID)
}

func isDir(ft int) bool { return ft == ftRoot || ft == ftWinDir }

// ---- server ----

// hlServer holds all per-window state for the 9P service.
type hlServer struct {
	mu      sync.RWMutex
	windows map[int]*winState
}

func newHLServer() *hlServer {
	return &hlServer{windows: make(map[int]*winState)}
}

func (s *hlServer) addWin(id int) *winState {
	ws := newWinState(id)
	s.mu.Lock()
	s.windows[id] = ws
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
	s.mu.Unlock()
}

func (s *hlServer) winIDs() []int {
	s.mu.RLock()
	ids := make([]int, 0, len(s.windows))
	for id := range s.windows {
		ids = append(ids, id)
	}
	s.mu.RUnlock()
	return ids
}

// ---- 9P ----

// fidAux holds per-fid state.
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

func makeQID(ft, winID int) plan9.Qid {
	qt := uint8(plan9.QTFILE)
	if isDir(ft) {
		qt = plan9.QTDIR
	}
	return plan9.Qid{Type: qt, Path: makePath(ft, winID)}
}

func makeDir(ft, winID int) plan9.Dir {
	now := uint32(time.Now().Unix())
	var name string
	var mode plan9.Perm
	if isDir(ft) {
		mode = plan9.DMDIR | 0555
	}
	switch ft {
	case ftRoot:
		name = "/"
	case ftWinDir:
		name = strconv.Itoa(winID)
	case ftAddr:
		name = "addr"
		mode = 0222
	case ftHighlight:
		name = "highlight"
		mode = 0666
	}
	return plan9.Dir{
		Qid:   makeQID(ft, winID),
		Mode:  mode,
		Atime: now, Mtime: now,
		Name: name,
		Uid:  "none", Gid: "none", Muid: "none",
	}
}

// buildSrv9p constructs the srv9p.Server that implements the filesystem.
func (s *hlServer) buildSrv9p() *srv9p.Server {
	return &srv9p.Server{
		Attach: func(_ context.Context, fid, _ *srv9p.Fid, _, _ string) (plan9.Qid, error) {
			qid := makeQID(ftRoot, 0)
			fid.SetAux(&fidAux{ft: ftRoot})
			fid.SetQid(qid)
			return qid, nil
		},
		Walk:  s.srvWalk,
		Open:  s.srvOpen,
		Read:  s.srvRead,
		Write: s.srvWrite,
		Stat: func(_ context.Context, fid *srv9p.Fid) (*plan9.Dir, error) {
			a := fid.Aux().(*fidAux)
			d := makeDir(a.ft, a.winID)
			return &d, nil
		},
		Clunk: s.srvClunk,
	}
}

func (s *hlServer) srvWalk(_ context.Context, fid, newfid *srv9p.Fid, names []string) ([]plan9.Qid, error) {
	a := fid.Aux().(*fidAux)

	if len(names) == 0 {
		newA := *a
		newfid.SetAux(&newA)
		return nil, nil
	}

	curFt, curWin := a.ft, a.winID
	var qids []plan9.Qid
	for i, name := range names {
		nft, nwin, err := walkStep(s, curFt, curWin, name)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			break
		}
		qids = append(qids, makeQID(nft, nwin))
		curFt, curWin = nft, nwin
	}
	newfid.SetAux(&fidAux{ft: curFt, winID: curWin})
	newfid.SetQid(makeQID(curFt, curWin))
	return qids, nil
}

func walkStep(s *hlServer, ft, winID int, name string) (int, int, error) {
	if name == ".." {
		if ft == ftWinDir {
			return ftRoot, 0, nil
		}
		return ftRoot, 0, nil
	}
	switch ft {
	case ftRoot:
		id, err := strconv.Atoi(name)
		if err != nil || s.getWin(id) == nil {
			return 0, 0, fmt.Errorf("no such file")
		}
		return ftWinDir, id, nil
	case ftWinDir:
		switch name {
		case "addr":
			return ftAddr, winID, nil
		case "highlight":
			return ftHighlight, winID, nil
		}
		return 0, 0, fmt.Errorf("no such file")
	default:
		return 0, 0, fmt.Errorf("not a directory")
	}
}

func (s *hlServer) srvOpen(_ context.Context, fid *srv9p.Fid, mode uint8) error {
	a := fid.Aux().(*fidAux)
	m := mode & 3

	switch a.ft {
	case ftRoot, ftWinDir:
		a.rbuf = s.buildDirListing(a.ft, a.winID)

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

func (s *hlServer) buildDirListing(ft, winID int) []byte {
	var dirs []plan9.Dir
	switch ft {
	case ftRoot:
		for _, id := range s.winIDs() {
			dirs = append(dirs, makeDir(ftWinDir, id))
		}
	case ftWinDir:
		dirs = append(dirs,
			makeDir(ftAddr, winID),
			makeDir(ftHighlight, winID),
		)
	}
	var buf []byte
	for _, d := range dirs {
		if b, err := d.Bytes(); err == nil {
			buf = append(buf, b...)
		}
	}
	return buf
}

func (s *hlServer) srvRead(_ context.Context, fid *srv9p.Fid, data []byte, offset int64) (int, error) {
	a := fid.Aux().(*fidAux)
	return fid.ReadBytes(data, offset, a.rbuf)
}

func (s *hlServer) srvWrite(_ context.Context, fid *srv9p.Fid, data []byte, offset int64) (int, error) {
	a := fid.Aux().(*fidAux)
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


