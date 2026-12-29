package ui

import (
	"fmt"
	"log"

	"fyne.io/fyne/v2"
	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
)

// bindWindowKeys runs after a workspace window has been shown. A grab on the
// window also covers its embedded clients, which can own X11 keyboard focus.
func (s *screen) bindWindowKeys() {
	id, err := nativeWindowID(s.win)
	if err != nil {
		return
	}
	conn, err := xgb.NewConn()
	if err != nil {
		log.Printf("ui: open X11 connection for window shortcuts: %v", err)
		return
	}
	actions, err := s.grabWindowKeys(conn, xproto.Window(id))
	if err != nil {
		log.Printf("ui: register window shortcuts: %v", err)
		conn.Close()
		return
	}
	closed := false
	s.releaseWindowKeys = func() {
		closed = true
		s.grabFullScreenSidebarKey = nil
		conn.Close()
		s.releaseWindowKeys = nil
	}
	go watchWindowKeys(conn, actions, func(action func()) {
		fyne.Do(func() {
			if !closed {
				action()
			}
		})
	})
}

type windowChord struct {
	key       xproto.Keycode
	modifiers uint16
}

type windowKeyActions map[windowChord]func()

func (actions windowKeyActions) add(key xproto.Keycode, modifiers uint16, locks []uint16, action func()) {
	for _, lock := range locks {
		actions[windowChord{key, modifiers | lock}] = action
	}
}

func (s *screen) grabWindowKeys(conn *xgb.Conn, window xproto.Window) (windowKeyActions, error) {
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
	actions := make(windowKeyActions)
	if f11, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xffc8); ok { // XK_F11
		if err := grabKeyWithLocks(conn, window, f11, 0, masks); err != nil {
			log.Printf("ui: grab F11: %v", err)
		} else {
			actions.add(f11, 0, masks, s.toggleFullScreen)
		}
	}
	if f3, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xffc0); ok { // XK_F3
		const sidebarModifiers = xproto.ModMaskControl | xproto.ModMaskShift
		actions.add(f3, sidebarModifiers, masks, s.toggleFullScreenSidebar)
		s.grabFullScreenSidebarKey = func(enabled bool) error {
			if enabled {
				return grabKeyWithLocks(conn, window, f3, sidebarModifiers, masks)
			}
			return xproto.UngrabKeyChecked(conn, f3, window, xproto.ModMaskAny).Check()
		}
	}
	if tab, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, 0xff09); ok { // XK_Tab
		s.grabTabNavigation(conn, window, tab, masks, actions)
	}
	const moveTabModifiers = xproto.ModMaskControl | xproto.ModMaskShift
	for _, key := range []struct {
		keysym uint32
		label  string
		step   int
	}{
		{0xff55, "PageUp", -1},  // XK_Prior
		{0xff56, "PageDown", 1}, // XK_Next
	} {
		code, ok := keycodeForKeysym(mapping.Keysyms, int(mapping.KeysymsPerKeycode), first, key.keysym)
		if !ok {
			continue
		}
		if err := grabKeyWithLocks(conn, window, code, moveTabModifiers, masks); err != nil {
			log.Printf("ui: grab Ctrl+Shift+%s: %v", key.label, err)
			continue
		}
		step := key.step
		actions.add(code, moveTabModifiers, masks, func() { s.moveSelectedTab(step) })
	}
	return actions, nil
}

func (s *screen) grabTabNavigation(conn *xgb.Conn, window xproto.Window, tab xproto.Keycode, masks []uint16, actions windowKeyActions) {
	for _, step := range []int{1, -1} {
		modifiers := uint16(xproto.ModMaskControl)
		if step < 0 {
			modifiers |= xproto.ModMaskShift
		}
		if err := grabKeyWithLocks(conn, window, tab, modifiers, masks); err != nil {
			log.Printf("ui: grab Tab with X11 modifiers %#x: %v", modifiers, err)
			continue
		}
		actions.add(tab, modifiers, masks, func() { s.cycleTabs(step) })
	}
}

func grabKeyWithLocks(conn *xgb.Conn, window xproto.Window, key xproto.Keycode, modifiers uint16, locks []uint16) error {
	for i, mask := range locks {
		err := xproto.GrabKeyChecked(conn, false, window, modifiers|mask, key,
			xproto.GrabModeAsync, xproto.GrabModeAsync).Check()
		if err != nil {
			// Remove any grabs that succeeded before a conflicting lock state.
			for _, acquired := range locks[:i] {
				xproto.UngrabKey(conn, key, window, modifiers|acquired)
			}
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

func watchWindowKeys(conn *xgb.Conn, actions windowKeyActions, dispatch func(func())) {
	pending := make(map[xproto.Keycode]func())
	for {
		event, eventErr := conn.WaitForEvent()
		if event == nil && eventErr == nil {
			return
		}
		switch key := event.(type) {
		case xproto.KeyPressEvent:
			// Match modifiers at press time: Ctrl or Shift may be released
			// before Tab. X11 stores mouse button state above the modifier bits.
			if pending[key.Detail] == nil {
				pending[key.Detail] = actions[windowChord{key.Detail, key.State & 0xff}]
			}
		case xproto.KeyReleaseEvent:
			action := pending[key.Detail]
			if action == nil {
				action = actions[windowChord{key.Detail, key.State & 0xff}]
			}
			if action == nil {
				continue
			}
			// X11 autorepeat can generate synthetic releases while the key is held.
			state, err := xproto.QueryKeymap(conn).Reply()
			if err == nil && state.Keys[key.Detail/8]&(1<<(key.Detail%8)) == 0 {
				delete(pending, key.Detail)
				dispatch(action)
			}
		}
	}
}
