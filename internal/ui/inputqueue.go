package ui

import (
	"io"
	"sync"
	"time"
)

// This file keeps terminal traffic towards the session off the UI thread: a
// write on a stalled connection blocks, and on the Fyne goroutine that freezes
// the whole window.

// maxQueuedInput bounds the input waiting to be written to one session.
const maxQueuedInput = 1 << 20

// closeWait is how long ending a session waits for its transport to close
// before letting the close finish on its own.
const closeWait = 200 * time.Millisecond

// inputOp is one write, or a resize when data is nil.
type inputOp struct {
	data       []byte
	cols, rows int
}

// inputQueue writes a session's input and resizes from its own goroutine, in
// the order they were queued.
type inputQueue struct {
	write  func([]byte)
	resize func(cols, rows int)

	mu   sync.Mutex
	wake *sync.Cond
	ops  []inputOp
	// size is the input bytes queued or being written.
	size    int
	stopped bool
	// done is closed by stop; the output pump of the session watches it too.
	done chan struct{}
}

// newInputQueue starts the writer. resize may be nil for transports without a
// window size. The caller must stop the queue.
func newInputQueue(write func([]byte), resize func(cols, rows int)) *inputQueue {
	q := &inputQueue{write: write, resize: resize, done: make(chan struct{})}
	q.wake = sync.NewCond(&q.mu)
	go q.run()
	return q
}

// send queues a copy of data. It reports false when the data was discarded
// because the session is not taking input and the queue is full. It is all or
// nothing, and an empty queue takes any size, so a large paste is never cut.
func (q *inputQueue) send(data []byte) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped || len(data) == 0 {
		return true
	}
	if q.size > 0 && q.size+len(data) > maxQueuedInput {
		return false
	}
	q.size += len(data)
	q.ops = append(q.ops, inputOp{data: append([]byte(nil), data...)})
	q.wake.Signal()
	return true
}

// sendSize queues a resize. One that directly follows another replaces it, so
// only resizes separated by input are all sent.
func (q *inputQueue) sendSize(cols, rows int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped || q.resize == nil {
		return
	}
	op := inputOp{cols: cols, rows: rows}
	if last := len(q.ops) - 1; last >= 0 && q.ops[last].data == nil {
		q.ops[last] = op
		return
	}
	q.ops = append(q.ops, op)
	q.wake.Signal()
}

// stop drops what is queued and ends the writer. A write already in progress
// returns when the transport is closed.
func (q *inputQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return
	}
	q.stopped = true
	q.ops = nil
	close(q.done)
	q.wake.Signal()
}

func (q *inputQueue) run() {
	for {
		op, ok := q.next()
		if !ok {
			return
		}
		if op.data == nil {
			q.resize(op.cols, op.rows)
			continue
		}
		q.write(op.data)
		q.mu.Lock()
		q.size -= len(op.data)
		q.mu.Unlock()
	}
}

// next blocks until there is something to write or the queue is stopped.
func (q *inputQueue) next() (inputOp, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.ops) == 0 && !q.stopped {
		q.wake.Wait()
	}
	if q.stopped {
		return inputOp{}, false
	}
	op := q.ops[0]
	q.ops[0] = inputOp{} // release the written data
	q.ops = q.ops[1:]
	return op, true
}

// closeBounded closes transport without letting a stalled connection hold the
// caller: an SSH channel close is itself a write, and waits behind a stuck one.
func closeBounded(transport io.Closer) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = transport.Close() // the session is over; nothing can act on a failure
	}()
	select {
	case <-done:
	case <-time.After(closeWait):
	}
}

// startInput replaces the panel's input writer with one for a new session.
func (p *sessionPanel) startInput(write func([]byte), resize func(cols, rows int)) *inputQueue {
	p.stopInput()
	p.input = newInputQueue(write, resize)
	return p.input
}

func (p *sessionPanel) stopInput() {
	if p.input != nil {
		p.input.stop()
		p.input = nil
	}
}

// inputDone is closed when the current session's input writer stops, which is
// when the session ends.
func (p *sessionPanel) inputDone() <-chan struct{} {
	if p.input == nil {
		return nil
	}
	return p.input.done
}

// endTransport stops the input writer and closes the session's transport.
func (p *sessionPanel) endTransport(transport io.Closer) {
	p.stopInput()
	closeBounded(transport)
}

// queueInput is the terminal's send callback over q.
func (p *sessionPanel) queueInput(q *inputQueue) func([]byte) {
	return func(data []byte) {
		if !q.send(data) {
			p.setProblem("Input discarded: the session is not accepting data.")
		}
	}
}
