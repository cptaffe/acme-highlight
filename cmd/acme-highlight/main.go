// acme-highlight: persistent highlight service for acme.
//
// Maintains anchor-based highlights that survive acme's Get operation.
// Anchors are stored as W3C Text Fragment-compatible records so that
// highlighted spans can be relocated after body replacement.
//
// Usage:
//
//	acme-highlight
//
// The service posts a 9P socket at $NAMESPACE/acme-highlight.  Use the
// Highlight command to toggle highlights in the current selection.
package main

import (
	"context"
	"log"
	"os/signal"

	"github.com/cptaffe/acme-styles/logger"
	"github.com/cptaffe/acme-styles/watch"
	"github.com/cptaffe/p9srv"
	"go.uber.org/zap"
)

func main() {
	l, err := zap.NewProduction()
	if err != nil {
		log.Fatalf("init logger: %v", err)
	}
	zap.ReplaceGlobals(l)
	defer l.Sync() //nolint:errcheck

	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals...)
	defer stop()
	ctx = logger.NewContext(ctx, l)

	srvPath := p9srv.ServicePath("acme-highlight")

	srv := newHLServer()

	// Start the 9P service before watching windows so that the socket is
	// available immediately.
	conn, cleanup, err := p9srv.Post("acme-highlight")
	if err != nil {
		l.Fatal("listen", zap.String("path", srvPath), zap.Error(err))
	}
	go func() {
		<-ctx.Done()
		cleanup()
	}()
	l.Info("serving", zap.String("path", srvPath))
	go srv.buildSrv9p().Serve(conn, conn)

	// Watch all acme windows.
	wins, err := watch.Windows(ctx)
	if err != nil {
		l.Fatal("watch.Windows", zap.Error(err))
	}

	for info := range wins {
		ws := srv.addWin(info.ID)
		watcher, err := watch.Watch(ctx, info.ID, info.Name)
		if err != nil {
			l.Warn("watch.Watch failed, window won't be highlighted",
				zap.Int("id", info.ID),
				zap.String("name", info.Name),
				zap.Error(err),
			)
			srv.delWin(info.ID)
			continue
		}
		go func() {
			runWindow(ctx, ws, watcher)
			srv.delWin(ws.id)
		}()
	}

	l.Info("acme-highlight exiting")
}
