package ui

import "testing"

// A disabled entry ignores its reveal button, so a password left visible when
// the session starts could not be hidden again.
func TestSessionPanel_RevealedPassword_IsMaskedWhenConnecting(t *testing.T) {
	steps := map[string]func(*sessionPanel){
		"connecting": func(p *sessionPanel) { p.setConnecting("Connecting ...") },
		"connected":  func(p *sessionPanel) { p.setConnected(true) },
	}
	for name, step := range steps {
		t.Run(name, func(t *testing.T) {
			s := newTestScreen(t, &fakeStore{})
			panel := s.newSessionPanel(sampleProfile(t, "Box", "", "SSH", "box.example.com", 22))
			panel.password.SetText("secret")
			panel.password.Password = false

			step(panel)

			if !panel.password.Password {
				t.Error("the password stayed readable")
			}
		})
	}
}
