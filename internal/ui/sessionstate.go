package ui

import (
	"io"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// This file owns the connection state a session tab shows. Each protocol has
// its own lifecycle — SSH keeps a pty, the stream protocols share a socket, VNC
// drives a framebuffer and RDP waits on an external process — so there is no
// common session interface here. What is common is the bookkeeping around them:
// which buttons are usable, what the session area contains, and how a byte
// stream is pumped into the terminal.

// setConnecting disables Connect while a dial is in flight, so the user cannot
// start a second session from the same tab, and reports what is being
// contacted.
func (p *sessionPanel) setConnecting(status string) {
	p.connect.Disable()
	p.maskPassword()
	p.showMessage(status, widget.MediumImportance)
	p.setStatus(status)
}

// maskPassword hides a revealed password. Fyne's reveal button does nothing on a
// disabled entry, so one left readable could not be hidden during the session.
func (p *sessionPanel) maskPassword() {
	p.password.Password = true
	p.password.Refresh()
}

// setConnected flips the session controls between the live and the idle state.
//
// While a session is live the password field stays disabled because it was a
// one-shot input for that session, and the Config panel is hidden so the
// terminal owns the window height. Ending a session reverses both, whatever
// ended it: a user disconnect, a remote close, a failed launch or a crash of
// the child process.
func (p *sessionPanel) setConnected(connected bool) {
	if connected {
		p.connect.Disable()
		p.disconnect.Enable()
		p.maskPassword()
		p.password.Disable()
		p.maximiseTerminal()
		return
	}
	p.connect.Enable()
	// A split pane can still be closed after its session ends; the last pane of
	// the tab stays, because it is where the next session is started.
	p.disconnect.Enable()
	if p.pane == nil || p.pane.parent == nil {
		p.disconnect.Disable()
	}
	p.password.Enable()
	p.showMessage("Session not connected yet. Press Connect to start.", widget.LowImportance)
	p.restoreConfig()
}

// installSlot replaces the session area with content. The session area is a
// stacked container, so assigning the single object and refreshing it is the
// whole operation; the terminal, the VNC view and the placeholders all go
// through here.
func (p *sessionPanel) installSlot(content fyne.CanvasObject) {
	p.slot.Objects = []fyne.CanvasObject{content}
	p.slot.Refresh()
}

// maxPendingOutput bounds the output read but not yet drawn. It is also the
// most one UI turn parses, which is what keeps the window responsive under a
// flood: the emulator costs on the order of a microsecond per byte.
const maxPendingOutput = 32 * 1024

// pumpBytes copies r into apply until it ends, then calls closed once.
//
// Both callbacks run on the Fyne goroutine: the readers run off the UI thread.
// Output that arrives while a delivery is already queued is appended to it, so
// a burst of reads between two frames reaches apply as one write and costs one
// repaint instead of one per read. Order is kept, and closed is queued after
// the last delivery.
//
// Once maxPendingOutput bytes are waiting, the reader blocks until the UI takes
// them, so the backpressure reaches the peer. Closing stop means the session was
// ended here: what is still waiting is dropped and a blocked reader returns. A
// nil stop never closes.
func pumpBytes(r io.Reader, stop <-chan struct{}, apply func([]byte), closed func()) {
	out := outputBuffer{stop: stop, apply: apply, taken: make(chan struct{}, 1)}
	buffer := make([]byte, maxPendingOutput)
	for {
		n, err := r.Read(buffer)
		if n > 0 && !out.add(buffer[:n]) {
			err = io.ErrClosedPipe
		}
		if err != nil {
			runOnUI(closed)
			return
		}
	}
}

// outputBuffer holds what a session's reader has read and the UI has not taken.
type outputBuffer struct {
	stop  <-chan struct{}
	apply func([]byte)
	// taken wakes a reader waiting for room.
	taken chan struct{}

	mu        sync.Mutex
	pending   []byte
	scheduled bool
}

// add appends a copy of data, waiting for room first. It reports false when the
// session was ended.
func (o *outputBuffer) add(data []byte) bool {
	for {
		if o.stopped() {
			return false
		}
		o.mu.Lock()
		if len(o.pending) == 0 || len(o.pending)+len(data) <= maxPendingOutput {
			break
		}
		o.mu.Unlock()
		select {
		case <-o.taken:
		case <-o.stop:
		}
	}
	o.pending = append(o.pending, data...)
	queue := !o.scheduled
	o.scheduled = true
	o.mu.Unlock()
	if queue {
		runOnUI(o.deliver)
	}
	return true
}

// deliver hands the waiting output to apply. It runs on the UI goroutine.
func (o *outputBuffer) deliver() {
	o.mu.Lock()
	data := o.pending
	o.pending = nil
	o.scheduled = false
	o.mu.Unlock()
	select {
	case o.taken <- struct{}{}:
	default:
	}
	// A terminal opened since must not receive an ended session's output.
	if len(data) > 0 && !o.stopped() {
		o.apply(data)
	}
}

func (o *outputBuffer) stopped() bool {
	select {
	case <-o.stop:
		return true
	default:
		return false
	}
}
