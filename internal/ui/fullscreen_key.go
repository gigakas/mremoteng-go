package ui

import (
	"log"

	"fyne.io/fyne/v2"
	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// bindFullScreenKey runs after the main window has been shown. Fyne's desktop
// shortcut dispatcher requires a modifier, and embedded clients can own X11
// keyboard focus. A grab on the main window covers both it and its children.
func (s *screen) bindFullScreenKey() {
	id, err := nativeWindowID(s.win)
	if err != nil {
		return
	}
	conn, err := xgb.NewConn()
	if err != nil {
		log.Printf("ui: register F11: %v", err)
		return
	}
	setup := xproto.Setup(conn)
	first, last := setup.MinKeycode, setup.MaxKeycode
	mapping, err := xproto.GetKeyboardMapping(conn, first, byte(last-first+1)).Reply()
	if err != nil {
		log.Printf("ui: read keyboard mapping for F11: %v", err)
		conn.Close()
		return
	}
	key, found := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xffc8) // XK_F11
	if !found {
		conn.Close()
		return
	}
	modifiers, err := xproto.GetModifierMapping(conn).Reply()
	if err != nil {
		log.Printf("ui: read lock modifiers for F11: %v", err)
		conn.Close()
		return
	}
	for _, mask := range lockKeyMasks(mapping, modifiers, first) {
		err := xproto.GrabKeyChecked(conn, false, xproto.Window(id), mask, key,
			xproto.GrabModeAsync, xproto.GrabModeAsync).Check()
		if err != nil {
			log.Printf("ui: grab F11: %v", err)
			conn.Close()
			return
		}
	}
	closed := false
	s.win.SetOnClosed(func() {
		closed = true
		conn.Close()
	})
	go watchFullScreenKey(conn, key, func() {
		fyne.Do(func() {
			if !closed {
				s.toggleFullScreen()
			}
		})
	})
}

// lockKeyMasks includes each combination of Caps Lock, Num Lock and Scroll Lock
// without consuming modified shortcuts such as Ctrl+F11 in remote sessions.
func lockKeyMasks(mapping *xproto.GetKeyboardMappingReply, modifiers *xproto.GetModifierMappingReply, first xproto.Keycode) []uint16 {
	locks := uint16(xproto.ModMaskLock)
	for _, keysym := range []uint32{0xff7f, 0xff14} { // XK_Num_Lock, XK_Scroll_Lock
		key, found := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, keysym)
		if !found {
			continue
		}
		for i, modifierKey := range modifiers.Keycodes {
			if modifierKey == key {
				locks |= 1 << (i / int(modifiers.KeycodesPerModifier))
			}
		}
	}
	masks := []uint16{0}
	for mask := locks; mask != 0; mask = (mask - 1) & locks {
		masks = append(masks, mask)
	}
	return masks
}

func watchFullScreenKey(conn *xgb.Conn, key xproto.Keycode, toggle func()) {
	for {
		event, eventErr := conn.WaitForEvent()
		if event == nil && eventErr == nil {
			return
		}
		released, ok := event.(xproto.KeyReleaseEvent)
		if !ok || released.Detail != key {
			continue
		}
		// X11 autorepeat can generate synthetic releases while the key is held.
		state, err := xproto.QueryKeymap(conn).Reply()
		if err == nil && state.Keys[key/8]&(1<<(key%8)) == 0 {
			toggle()
		}
	}
}
