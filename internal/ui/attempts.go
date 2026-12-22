package ui

// A connection is dialled off the UI thread, and the user can close its tab or
// pane before the dial returns. Each attempt takes a number; ending the session
// moves the number on, so a late result knows nobody is waiting for it and
// releases what it opened instead of attaching it to a closed panel.

// beginAttempt numbers a new connection attempt.
func (p *sessionPanel) beginAttempt() int {
	p.attempt++
	return p.attempt
}

// cancelAttempts makes every attempt still in flight stale.
func (p *sessionPanel) cancelAttempts() { p.attempt++ }

// stale reports whether the result of an attempt is no longer wanted.
func (p *sessionPanel) stale(attempt int) bool { return attempt != p.attempt }

// discard closes a session that arrived too late, with the window made for it.
func discard(session interface{ Close() error }, area embeddedArea) {
	if session != nil {
		_ = session.Close() // nobody is left to report a close failure to
	}
	if area != nil {
		area.Destroy()
	}
}
