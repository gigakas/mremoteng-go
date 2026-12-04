package ui

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// modal is a modal popup that returns the keyboard where it was when it closes.
// Fyne's popup takes the canvas focus when it opens and never gives it back, so
// after any dialog the terminal stayed deaf to typing until it was clicked
// again.
type modal struct {
	*widget.PopUp

	screen   *screen
	previous fyne.Focusable
	closed   bool
}

// showModal wraps content in a modal popup centred on the window canvas and
// shows it. The requested size is the maximum; short content shrinks to its
// minimum height so dialogs do not leave a large empty area below the buttons.
func (s *screen) showModal(content fyne.CanvasObject, size fyne.Size) *modal {
	var previous fyne.Focusable
	if canvas := s.win.Canvas(); canvas != nil {
		previous = canvas.Focused()
	}
	s.beginModal()
	padded := container.NewPadded(content)
	popup := widget.NewModalPopUp(padded, s.win.Canvas())
	width := size.Width
	height := size.Height
	// Fit small dialogs to content so they don't leave a large empty area below the
	// buttons. Large dialogs keep their requested height: scrollable content reports
	// a small MinSize but still needs the room.
	if size.Height <= 360 {
		if minH := padded.MinSize().Height; minH > 0 && minH < height {
			height = minH
		}
	}
	popup.Resize(fyne.NewSize(width, height))
	popup.Show()
	return &modal{PopUp: popup, screen: s, previous: previous}
}

// Hide closes the popup, gives the keyboard back to whatever had it before and, once
// no dialog is left, brings the embedded session windows back.
func (m *modal) Hide() {
	if m.closed {
		return
	}
	m.closed = true
	m.PopUp.Hide()
	if m.screen != nil {
		m.screen.endModal()
	}
	if m.previous == nil || m.screen == nil || m.screen.win == nil {
		return
	}
	if canvas := m.screen.win.Canvas(); canvas != nil {
		canvas.Focus(m.previous)
	}
	m.previous = nil
}

// showMessage reports something the user must not miss, in a modal with a single
// button. A status line is invisible behind the window that raised it, which is how
// the host-key and FreeRDP failures stayed unnoticed.
func (s *screen) showMessage(title, message string) {
	body := widget.NewLabel(message)
	body.Wrapping = fyne.TextWrapWord
	var popup *modal
	close := widget.NewButton("Close", func() { popup.Hide() })
	close.Importance = widget.HighImportance
	content := container.NewVBox(
		widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		body,
		container.NewHBox(layout.NewSpacer(), close),
	)
	popup = s.showModal(content, fyne.NewSize(500, 220))
}

// beginModal keeps the native session windows out of the way while a dialog is open.
// An embedded RDP session is an X11 child window, so X composites it above everything
// this process draws into the same window: every dialog — ours or Fyne's own — opens
// behind it and the user has to disconnect to read one. The session keeps running;
// only its window is unmapped, and the last dialog to close maps it back.
func (s *screen) beginModal() {
	if s.modalDepth == 0 {
		s.setEmbeddedSessionsVisible(false)
	}
	s.modalDepth++
}

// endModal brings the session windows back once the last dialog has closed.
func (s *screen) endModal() {
	s.modalDepth--
	if s.modalDepth > 0 {
		return
	}
	s.modalDepth = 0
	s.setEmbeddedSessionsVisible(true)
}

// modalGuard brackets a dialog this package does not own, Fyne's file chooser being
// the only one, and returns the function that ends the bracket exactly once: the
// chooser reports both a pick and a cancel through the same callback.
func (s *screen) modalGuard() func() {
	s.beginModal()
	var once sync.Once
	return func() { once.Do(s.endModal) }
}

// showConfirm asks a yes/no question in a dialog of our own instead of Fyne's, which
// draws straight into the canvas and would therefore land behind an embedded session.
func (s *screen) showConfirm(title, message string, onConfirm, onDecline func()) {
	body := widget.NewLabel(message)
	body.Wrapping = fyne.TextWrapWord
	var popup *modal
	answer := func(accepted bool) {
		if accepted {
			// Run the action first: it may open another dialog, and closing this one
			// before it would map the session for a frame in between.
			onConfirm()
			popup.Hide()
			return
		}
		popup.Hide()
		if onDecline != nil {
			onDecline()
		}
	}
	confirm := widget.NewButton("Confirm", func() { answer(true) })
	confirm.Importance = widget.HighImportance
	cancel := widget.NewButton("Cancel", func() { answer(false) })
	content := container.NewVBox(
		widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		body,
		container.NewHBox(layout.NewSpacer(), cancel, confirm),
	)
	popup = s.showModal(content, fyne.NewSize(460, 200))
}
