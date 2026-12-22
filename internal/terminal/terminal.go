// Package terminal wraps a VT100/xterm emulator so the SSH session can render
// a console inside the application instead of requiring an external terminal.
//
// The emulator interprets escape sequences; this package exposes a snapshot of
// the visible screen that the UI paints and a bounded scrollback history.
package terminal

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/hinshun/vt10x"
)

// Color identifiers used by Snapshot cells. Palette entries 0-255 follow the
// xterm palette; the two defaults resolve to the UI's foreground/background.
const (
	DefaultFG int32 = -1
	DefaultBG int32 = -2
)

// Cell is one screen position.
type Cell struct {
	Rune rune
	FG   int32
	BG   int32
}

// Snapshot is the visible screen plus cursor state.
type Snapshot struct {
	Cells    [][]Cell
	Cols     int
	Rows     int
	CursorX  int
	CursorY  int
	CursorOn bool
	Title    string
}

// Modes is the terminal state that changes how input is translated: whether the
// program wants pointer events, and whether it owns the view through the
// alternate screen.
type Modes struct {
	// MouseReporting is set by DECSET 9, 1000, 1002 or 1003: the program asks
	// for pointer events, wheel included.
	MouseReporting bool
	// MouseSGR selects the SGR encoding (DECSET 1006) over the legacy one, which
	// has no codes for the wheel.
	MouseSGR bool
	// AltScreen is set by DECSET 47, 1047 or 1049: a full-screen program draws
	// on its own screen, so its frames are not scrollback.
	AltScreen bool
	// AppCursor is set by DECSET 1: arrow keys must go out as SS3 sequences.
	AppCursor bool
}

// Modes reports the input-related terminal modes.
func (e *Emulator) Modes() Modes {
	e.term.Lock()
	defer e.term.Unlock()
	mode := e.term.Mode()
	return Modes{
		MouseReporting: mode&vt10x.ModeMouseMask != 0,
		MouseSGR:       mode&vt10x.ModeMouseSgr != 0,
		AltScreen:      mode&vt10x.ModeAltScreen != 0,
		AppCursor:      mode&vt10x.ModeAppCursor != 0,
	}
}

// historyLimit bounds the scrollback so a long session cannot grow without
// limit.
const historyLimit = 2000

// Emulator interprets terminal output and exposes the resulting screen plus a
// scrollback of the lines that scrolled off the top.
type Emulator struct {
	term    vt10x.Terminal
	history []string
	last    []string
	// historyCells and lastCells mirror history and last with colours, so
	// scrolled-back lines keep the styling they had on screen.
	historyCells [][]Cell
	lastCells    [][]Cell
	// sanitizer bounds the escape parameters before vt10x parses them.
	sanitizer escapeSanitizer
	// pending holds the start of a rune that a read cut in half.
	pending []byte
}

// New creates an emulator sized in character cells.
func New(cols, rows int) *Emulator {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	return &Emulator{term: vt10x.New(vt10x.WithSize(cols, rows))}
}

// writeChunkBytes caps how much of a run without newlines is fed per step, so a
// single enormous line cannot make one step unbounded.
const writeChunkBytes = 8 * 1024

// Write feeds terminal output into the emulator and records scrolled lines.
//
// The scrollback is rebuilt by comparing consecutive screens, and that
// comparison can only recognise a shift smaller than the screen is tall. A block
// larger than the screen - a build log, a cat of a big file - would therefore
// scroll past unnoticed, so the input is fed in steps that end at a newline and
// carry at most rows-1 of them. Splitting there never cuts an escape sequence: a
// newline is not part of one, and a CRLF stays together.
//
// Write always reports len(p) bytes consumed. Bytes it cannot interpret yet - the
// start of a rune cut in half by a read - are held for the next call.
func (e *Emulator) Write(p []byte) (int, error) {
	consumed := len(p)
	clean := e.cleanInput(p)
	dropsHistory := bytes.Contains(clean, eraseScrollback)
	e.feedScreens(clean)
	if dropsHistory {
		e.history, e.historyCells = nil, nil
	}
	return consumed, nil
}

// cleanInput prepares the bytes of one write for vt10x: it joins a rune held
// from the previous write, holds a rune this one cut in half, and bounds the
// escape parameters.
func (e *Emulator) cleanInput(p []byte) []byte {
	input := p
	if len(e.pending) > 0 {
		input = append(e.pending, p...)
		e.pending = nil
	}
	if tail := incompleteRuneTail(input); tail > 0 {
		// A read can split a rune. vt10x drops a rune it cannot decode, so
		// hold the start and prepend it to the next write.
		e.pending = append([]byte(nil), input[len(input)-tail:]...)
		input = input[:len(input)-tail]
	}
	return e.sanitizer.sanitize(input, e.paramLimit())
}

// feedScreens feeds cleaned output one screen step at a time, so trackScroll can
// align consecutive screens.
func (e *Emulator) feedScreens(clean []byte) {
	for len(clean) > 0 {
		chunk := e.nextChunk(clean)
		written, panicked := e.feed(chunk)
		if panicked || written <= 0 {
			// A panic or no progress: stop instead of spinning on the same
			// bytes. e.feed already kept the panic from escaping.
			return
		}
		clean = clean[written:]
		e.trackScroll()
	}
}

// incompleteRuneTail reports how many trailing bytes start a rune that is not
// complete yet, so they can wait for the rest of it.
func incompleteRuneTail(p []byte) int {
	for start := len(p) - 1; start >= 0 && start >= len(p)-utf8.UTFMax; start-- {
		if !utf8.RuneStart(p[start]) {
			continue
		}
		if utf8.FullRune(p[start:]) {
			return 0
		}
		return len(p) - start
	}
	return 0
}

// paramLimit is the largest escape parameter a screen of this size can use. The
// floor keeps the DEC private modes, which go up to 2026, intact.
func (e *Emulator) paramLimit() int {
	cols, rows := e.term.Size()
	limit := 2 * max(cols, rows)
	if limit < minEscapeParam {
		limit = minEscapeParam
	}
	return limit
}

// feed writes one chunk into vt10x and reports a recovered panic instead of
// letting it escape. The sanitizer in front of it is meant to keep vt10x inside
// what it can represent; this is the backstop for anything it misses, because an
// emulator bug must not take the application down with it.
func (e *Emulator) feed(chunk []byte) (written int, panicked bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			written, panicked = 0, true
		}
	}()
	written, _ = e.term.Write(chunk)
	return written, false
}

// nextChunk returns the next slice to feed: it ends at a newline and carries at
// most rows-1 newlines, which keeps every step alignable by trackScroll.
func (e *Emulator) nextChunk(p []byte) []byte {
	_, rows := e.term.Size()
	// Half a screen per step: the alignment needs real rows on both sides, and a
	// step of rows-1 leaves only one row to compare, which is usually blank right
	// after a scroll.
	perStep := rows / 2
	if perStep < 1 {
		perStep = 1
	}
	limit := len(p)
	if limit > writeChunkBytes {
		limit = writeChunkBytes
	}
	newlines := 0
	for i := 0; i < limit; i++ {
		if p[i] != '\n' {
			continue
		}
		newlines++
		if newlines >= perStep {
			return p[:i+1]
		}
	}
	return p[:limit]
}

// eraseScrollback is ESC[3J, which `clear` sends to drop the scrollback too.
var eraseScrollback = []byte("\x1b[3J")

// trackScroll appends lines that left the screen. Shell output scrolls one or a
// few rows at a time; the detection compares the previous screen with the new
// one and is deliberately conservative.
func (e *Emulator) trackScroll() {
	snapshot := e.Snapshot()
	current := linesOf(snapshot)
	// A program on the alternate screen redraws its whole view on every change;
	// those frames are its interface, not shell output, so recording them would
	// fill the scrollback with pieces of it.
	if e.Modes().AltScreen {
		e.last, e.lastCells = current, snapshot.Cells
		return
	}
	if e.last == nil {
		e.last, e.lastCells = current, snapshot.Cells
		return
	}
	rows := len(current)
	if len(e.last) != rows {
		e.last, e.lastCells = current, snapshot.Cells
		return
	}
	// An unchanged screen is a redraw (prompt, cursor move), not a scroll:
	// recording it would duplicate history.
	if equalLines(current, e.last) {
		return
	}
	for shift := 1; shift < rows; shift++ {
		matches := true
		compared := 0
		for row := 0; row < rows-shift; row++ {
			previous := e.last[row+shift]
			// A blank row at the bottom of the previous screen is the cursor
			// line before the newline: treat it as a wildcard.
			if previous == "" {
				continue
			}
			if previous != current[row] {
				matches = false
				break
			}
			compared++
		}
		if !matches || compared == 0 {
			continue
		}
		e.history = append(e.history, e.last[:shift]...)
		e.historyCells = append(e.historyCells, e.lastCells[:shift]...)
		if len(e.history) > historyLimit {
			e.history = append([]string(nil), e.history[len(e.history)-historyLimit:]...)
			e.historyCells = append([][]Cell(nil), e.historyCells[len(e.historyCells)-historyLimit:]...)
		}
		break
	}
	e.last, e.lastCells = current, snapshot.Cells
}

// equalLines compares two screens row by row.
func equalLines(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// screenLines returns the visible screen as plain text rows.
func (e *Emulator) screenLines() []string {
	return linesOf(e.Snapshot())
}

// linesOf converts a snapshot into plain text rows with trailing blanks trimmed.
func linesOf(snapshot Snapshot) []string {
	lines := make([]string, 0, snapshot.Rows)
	for _, row := range snapshot.Cells {
		var builder []rune
		for _, cell := range row {
			if cell.Rune == 0 {
				builder = append(builder, ' ')
				continue
			}
			builder = append(builder, cell.Rune)
		}
		lines = append(lines, strings.TrimRight(string(builder), " "))
	}
	return lines
}

// Lines returns the scrollback followed by the visible screen.
func (e *Emulator) Lines() []string {
	lines := append([]string(nil), e.history...)
	return append(lines, e.screenLines()...)
}

// HistoryLen reports how many scrollback lines are stored.
func (e *Emulator) HistoryLen() int {
	if e == nil {
		return 0
	}
	return len(e.history)
}

// History returns the scrollback lines, without the visible screen. Unlike
// Lines, this needs no Snapshot: the UI calls it on every scroll and render,
// and a second full screen copy there was expensive enough to visibly stall
// the terminal during a fast scroll burst. Callers must not mutate the
// result.
func (e *Emulator) History() []string {
	return e.history
}

// HistoryCells returns the scrollback with colours, parallel to History.
// Callers must not mutate the result.
func (e *Emulator) HistoryCells() [][]Cell {
	return e.historyCells
}

// BufferText is the whole buffer: scrollback plus screen, trailing blanks
// trimmed.
func (e *Emulator) BufferText() string {
	lines := e.Lines()
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// Resize changes the screen size in character cells.
func (e *Emulator) Resize(cols, rows int) {
	if cols < 1 || rows < 1 {
		return
	}
	e.term.Resize(cols, rows)
}

// Size reports the current size in character cells.
func (e *Emulator) Size() (cols, rows int) {
	return e.term.Size()
}

// Snapshot copies the visible screen. The emulator lock is held while copying
// so a concurrent Write cannot produce a torn frame.
func (e *Emulator) Snapshot() Snapshot {
	e.term.Lock()
	defer e.term.Unlock()

	cols, rows := e.term.Size()
	cells := make([][]Cell, rows)
	for y := 0; y < rows; y++ {
		row := make([]Cell, cols)
		for x := 0; x < cols; x++ {
			glyph := e.term.Cell(x, y)
			row[x] = Cell{Rune: glyph.Char, FG: colorID(glyph.FG, DefaultFG), BG: colorID(glyph.BG, DefaultBG)}
		}
		cells[y] = row
	}
	cursor := e.term.Cursor()
	return Snapshot{
		Cells:    cells,
		Cols:     cols,
		Rows:     rows,
		CursorX:  cursor.X,
		CursorY:  cursor.Y,
		CursorOn: e.term.CursorVisible(),
		Title:    e.term.Title(),
	}
}

func colorID(color vt10x.Color, fallback int32) int32 {
	switch {
	case color == vt10x.DefaultFG:
		return DefaultFG
	case color == vt10x.DefaultBG:
		return DefaultBG
	default:
		return int32(color)
	}
}
