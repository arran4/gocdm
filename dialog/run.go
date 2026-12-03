package dialog

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var ErrCancelled = errors.New("cancelled")

// Cancellation waits for the first draw before stopping a running application;
// Stop before Run would otherwise be lost. The worker is joined on every exit.
func runDialog(app *tview.Application, root tview.Primitive, parent context.Context) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer app.Stop()
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrCancelled, err)
	}
	started, done, joined := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	afterDraw := app.GetAfterDrawFunc()
	app.SetAfterDrawFunc(func(screen tcell.Screen) {
		if afterDraw != nil {
			afterDraw(screen)
		}
		once.Do(func() { close(started) })
	})
	go func() {
		defer close(joined)
		select {
		case <-done:
			return
		case <-ctx.Done():
		}
		select {
		case <-done:
			return
		case <-started:
			app.Stop()
		}
	}()
	err := app.SetRoot(root, true).Run()
	close(done)
	<-joined
	if cancelled := ctx.Err(); cancelled != nil {
		return errors.Join(ErrCancelled, cancelled, err)
	}
	return err
}
