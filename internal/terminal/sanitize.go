package terminal

// A remote host chooses every byte the emulator parses, and vt10x trusts the
// numeric parameters of a control sequence: ESC[-1@ panics in a slice
// expression, ESC[9223372036854775807@ overflows into one, and the tab commands
// loop that many times. This file bounds the parameters of a CSI sequence before
// vt10x sees it. The parse state lives in the sanitizer, not in one call, so a
// sequence split across Write calls is rewritten as a whole.

const (
	// escapeByte is ESC, which starts every control sequence.
	escapeByte = 0x1b
	// minEscapeParam is the floor of an escape parameter limit. DEC private
	// modes go up to 1049 (the alternate screen) and applications also use
	// 2004 and 2026, so the limit can only be clamped above those.
	minEscapeParam = 4096
	// vt10xBufferLimit is where vt10x stops waiting for the rest of a CSI
	// sequence and parses what it has. Past it the sanitizer stops rewriting,
	// so both sides agree on where the sequence ended.
	vt10xBufferLimit = 256
)

// escapeState is where the sanitizer is in the byte stream.
type escapeState int

const (
	// stateText is ordinary output and complete control sequences.
	stateText escapeState = iota
	// stateEscape is just after an ESC.
	stateEscape
	// stateParams is inside a CSI sequence, between ESC [ and its final byte.
	stateParams
)

// escapeSanitizer bounds the numeric parameters of the control sequences in the
// stream it is fed.
type escapeSanitizer struct {
	state escapeState
	// value is the parameter being read. emitting turns false once the value
	// passed the limit: the digits already written are kept and the rest are
	// dropped, which saturates the number instead of overflowing it.
	value    int
	emitting bool
	// length counts the bytes since ESC [ to match vt10x's own buffer limit.
	length int
}

// sanitize returns p with every escape parameter bounded by limit.
func (s *escapeSanitizer) sanitize(p []byte, limit int) []byte {
	clean := make([]byte, 0, len(p))
	for _, b := range p {
		clean = s.put(b, limit, clean)
	}
	return clean
}

// put feeds one byte and returns the bytes to hand to vt10x.
func (s *escapeSanitizer) put(b byte, limit int, clean []byte) []byte {
	switch s.state {
	case stateEscape:
		return s.putEscape(b, clean)
	case stateParams:
		return s.putParam(b, limit, clean)
	default:
		if b == escapeByte {
			s.state = stateEscape
		}
		return append(clean, b)
	}
}

// putEscape handles the byte after an ESC.
func (s *escapeSanitizer) putEscape(b byte, clean []byte) []byte {
	switch {
	case b == escapeByte:
		// A second ESC restarts the sequence, exactly as vt10x does.
	case b < 0x20 || b == 0x7f:
		// vt10x executes a control byte inside an escape and keeps parsing
		// the escape.
	case b == '[':
		s.state = stateParams
		s.value, s.emitting, s.length = 0, true, 1
	case b == 'c':
		// ESC c is RIS, a full reset. vt10x hands the screen bounds to clear()
		// in the wrong order, so on a screen wider than it is tall it empties
		// only a square in the top-left corner; the extra ESC[2J clears the
		// rest of the screen.
		s.state = stateText
		return append(clean, b, escapeByte, '[', '2', 'J')
	default:
		s.state = stateText
	}
	return append(clean, b)
}

// putParam handles a byte between ESC [ and the final byte.
func (s *escapeSanitizer) putParam(b byte, limit int, clean []byte) []byte {
	s.length++
	switch {
	case s.length >= vt10xBufferLimit:
		// vt10x parses an over-long sequence on its own; stop rewriting.
		s.state = stateText
	case b >= 0x40 && b <= 0x7e: // final byte ends the sequence
		s.state = stateText
	case b == escapeByte:
		s.state = stateEscape
	case b == 0x18 || b == 0x1a: // CAN, SUB cancel the parameters
		s.value, s.emitting = 0, true
	case b == '-':
		// No escape parameter is negative; dropping the sign turns -1 into 1.
		return clean
	case b >= '0' && b <= '9':
		return s.putDigit(b, limit, clean)
	case b == ';':
		s.value, s.emitting = 0, true
	}
	return append(clean, b)
}

// putDigit accumulates one digit of a parameter, or drops it once the parameter
// has saturated.
func (s *escapeSanitizer) putDigit(b byte, limit int, clean []byte) []byte {
	if !s.emitting {
		return clean
	}
	value := s.value*10 + int(b-'0')
	if value > limit {
		s.emitting = false
		return clean
	}
	s.value = value
	return append(clean, b)
}
