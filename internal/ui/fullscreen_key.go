package ui

import (
	"fmt"
	"log"

	"fyne.io/fyne/v2"
	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// bindFullScreenKeys runs after a workspace window has been shown. Fyne's desktop
// shortcut dispatcher requires a modifier, and embedded clients can own X11
// keyboard focus. A grab on the main window covers both it and its children.
func (s *screen) bindFullScreenKeys() {
	id, err := nativeWindowID(s.win)
	if err != nil {
		return
	}
	conn, err := xgb.NewConn()
	if err != nil {
		log.Printf("ui: open X11 connection for full-screen shortcuts: %v", err)
		return
	}
	actions, err := s.grabFullScreenKeys(conn, xproto.Window(id))
	if err != nil {
		log.Printf("ui: register full-screen shortcuts: %v", err)
		conn.Close()
		return
	}
	closed := false
	s.releaseFullScreenKeys = func() {
		closed = true
		s.grabFullScreenSidebarKey = nil
		conn.Close()
		s.releaseFullScreenKeys = nil
	}
	go watchFullScreenKeys(conn, actions, func(action func()) {
		fyne.Do(func() {
			if !closed {
				action()
			}
		})
	})
}

func (s *screen) grabFullScreenKeys(conn *xgb.Conn, window xproto.Window) (map[xproto.Keycode]func(), error) {
	setup := xproto.Setup(conn)
	first, last := setup.MinKeycode, setup.MaxKeycode
	mapping, err := xproto.GetKeyboardMapping(conn, first, byte(last-first+1)).Reply()
	if err != nil {
		return nil, fmt.Errorf("read keyboard mapping: %w", err)
	}
	modifiers, err := xproto.GetModifierMapping(conn).Reply()
	if err != nil {
		return nil, fmt.Errorf("read lock modifiers: %w", err)
	}
	masks := lockKeyMasks(mapping, modifiers, first)
	actions := make(map[xproto.Keycode]func(), 2)
	if f11, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xffc8); ok { // XK_F11
		if err := grabKeyWithLocks(conn, window, f11, 0, masks); err != nil {
			log.Printf("ui: grab F11: %v", err)
		} else {
			actions[f11] = s.toggleFullScreen
		}
	}
	if f3, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xffc0); ok { // XK_F3
		actions[f3] = s.toggleFullScreenSidebar
		s.grabFullScreenSidebarKey = func(enabled bool) error {
			if enabled {
				return grabKeyWithLocks(conn, window, f3, xproto.ModMaskControl|xproto.ModMaskShift, masks)
			}
			return xproto.UngrabKeyChecked(conn, f3, window, xproto.ModMaskAny).Check()
		}
	}
	return actions, nil
}

func grabKeyWithLocks(conn *xgb.Conn, window xproto.Window, key xproto.Keycode, modifiers uint16, locks []uint16) error {
	for _, mask := range locks {
		err := xproto.GrabKeyChecked(conn, false, window, modifiers|mask, key,
			xproto.GrabModeAsync, xproto.GrabModeAsync).Check()
		if err != nil {
			// Remove any grabs that succeeded before a conflicting lock state.
			xproto.UngrabKey(conn, key, window, xproto.ModMaskAny)
			return err
		}
	}
	return nil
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

func watchFullScreenKeys(conn *xgb.Conn, actions map[xproto.Keycode]func(), dispatch func(func())) {
	for {
		event, eventErr := conn.WaitForEvent()
		if event == nil && eventErr == nil {
			return
		}
		released, ok := event.(xproto.KeyReleaseEvent)
		if !ok {
			continue
		}
		key := released.Detail
		action, ok := actions[key]
		if !ok {
			continue
		}
		// X11 autorepeat can generate synthetic releases while the key is held.
		state, err := xproto.QueryKeymap(conn).Reply()
		if err == nil && state.Keys[key/8]&(1<<(key%8)) == 0 {
			dispatch(action)
		}
	}
}
