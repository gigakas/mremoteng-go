package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// NewInUseWindow tells the user that another instance already has the profile
// store open. It is a window because a launch from the desktop menu has no
// terminal to print to.
func NewInUseWindow(application fyne.App, path string) fyne.Window {
	window, _ := newInUseWindow(application, path)
	return window
}

func newInUseWindow(application fyne.App, path string) (fyne.Window, *widget.Button) {
	window := application.NewWindow("mRemoteNG Go")
	message := widget.NewLabel("mRemoteNG Go is already running with these connections:\n" + path +
		"\n\nTwo copies would overwrite each other's changes. Use the window that is already open.")
	message.Wrapping = fyne.TextWrapWord
	closeButton := widget.NewButton("Close", window.Close)
	window.SetContent(container.NewBorder(nil, container.NewCenter(closeButton), nil, nil, message))
	window.Resize(fyne.NewSize(520, 180))
	return window, closeButton
}
