package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestNewInUseWindow_Close_ClosesTheWindow(t *testing.T) {
	app := test.NewTempApp(t)
	window, closeButton := newInUseWindow(app, "/home/u/profiles.json")
	closed := false
	window.SetOnClosed(func() { closed = true })

	test.Tap(closeButton)

	if !closed {
		t.Error("the notice stayed open")
	}
}
