package dialog

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var ErrCancelled = errors.New("cancelled")

// Cancellation posts an event after the first draw. Only tview's event loop
// calls Stop while Run is active, including when it races with dialog exit.
func runDialog(app *tview.Application, root tview.Primitive, parent context.Context) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer app.Stop()
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrCancelled, err)
	}
	started := make(chan tcell.Screen, 1)
	done, joined := make(chan struct{}), make(chan struct{})
	cancelEvent := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	inputCapture := app.GetInputCapture()
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event == cancelEvent {
			app.Stop()
			return nil
		}
		if inputCapture != nil {
			return inputCapture(event)
		}
		return event
	})
	var once sync.Once
	afterDraw := app.GetAfterDrawFunc()
	app.SetAfterDrawFunc(func(screen tcell.Screen) {
		if afterDraw != nil {
			afterDraw(screen)
		}
		once.Do(func() { started <- screen })
	})
	go func() {
		defer close(joined)
		select {
		case <-done:
			return
		case <-ctx.Done():
		}
		var screen tcell.Screen
		select {
		case <-done:
			return
		case screen = <-started:
		}
		// PostEvent is nonblocking even when the screen stopped just
		// before the cancellation worker woke up.
		retry := time.NewTicker(10 * time.Millisecond)
		defer retry.Stop()
		for screen.PostEvent(cancelEvent) != nil {
			select {
			case <-done:
				return
			case <-retry.C:
			}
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
