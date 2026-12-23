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

type dialogRefresh struct {
	interval   time.Duration
	invalidate func()
	ready      *tcell.EventKey
	stop       func()
}

// Cancellation posts an event after the first draw. Only tview's event loop
// calls Stop while Run is active, including when it races with dialog exit.
func runDialog(app *tview.Application, root tview.Primitive, parent context.Context, refreshOptions ...dialogRefresh) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer app.Stop()
	var refresh dialogRefresh
	if len(refreshOptions) > 0 {
		refresh = refreshOptions[0]
	}
	if refresh.stop != nil {
		defer refresh.stop()
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrCancelled, err)
	}
	started := make(chan tcell.Screen, 1)
	done, joined := make(chan struct{}), make(chan struct{})
	cancelEvent := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	resumeEvent := tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModNone)
	refreshEvent := tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModNone)
	var activeScreen tcell.Screen // owned by the event loop
	inputCapture := app.GetInputCapture()
	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event == cancelEvent {
			app.Stop()
			return nil
		}
		if event == refresh.ready {
			return nil
		}
		if event == refreshEvent {
			if refresh.invalidate != nil {
				refresh.invalidate()
			}
			return nil
		}
		if activeScreen != nil && resyncKey(event.Key()) {
			// Repaint the terminal from tcell's model before handling the key.
			// An out-of-band tty write is invisible to incremental Show.
			activeScreen.Sync()
		}
		if event == resumeEvent || event.Key() == tcell.KeyCtrlL {
			if refresh.invalidate != nil {
				refresh.invalidate()
			}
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
		activeScreen = screen
		once.Do(func() { started <- screen })
	})
	go func() {
		defer close(joined)
		var screen tcell.Screen
		select {
		case <-done:
			return
		case screen = <-started:
		}
		var ticks <-chan time.Time
		if refresh.interval > 0 {
			ticker := time.NewTicker(refresh.interval)
			defer ticker.Stop()
			ticks = ticker.C
		}
		var vtTicks <-chan time.Time
		localVT, previousVT := localVTName(), ""
		if localVT != "" {
			previousVT = activeLinuxVT()
			if previousVT != "" {
				poll := time.NewTicker(250 * time.Millisecond)
				defer poll.Stop()
				vtTicks = poll.C
			}
		}
		for ctx.Err() == nil {
			select {
			case <-done:
				return
			case <-ctx.Done():
			case <-ticks:
				_ = screen.PostEvent(refreshEvent)
			case <-vtTicks:
				current := activeLinuxVT()
				if returnedToVT(localVT, previousVT, current) {
					// When the queue is temporarily full, retry on the next
					// observed poll instead of dropping the redraw.
					if screen.PostEvent(resumeEvent) != nil {
						continue
					}
				}
				if current != "" {
					previousVT = current
				}

			}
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

// Navigation and documented shortcuts provide the same recovery as Ctrl+L
// while keeping their original action. Ordinary character entry is incremental.
func resyncKey(key tcell.Key) bool {
	switch key {
	case tcell.KeyCtrlL, tcell.KeyTab, tcell.KeyBacktab, tcell.KeyUp, tcell.KeyDown,
		tcell.KeyLeft, tcell.KeyRight, tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn,
		tcell.KeyEnter, tcell.KeyEscape, tcell.KeyF1, tcell.KeyF2, tcell.KeyF3, tcell.KeyF4,
		tcell.KeyF5, tcell.KeyF6, tcell.KeyF7, tcell.KeyF8, tcell.KeyF9, tcell.KeyF10, tcell.KeyF11, tcell.KeyF12:
		return true
	}
	return false
}
