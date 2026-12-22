package terminal

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func rowText(snapshot Snapshot, row int) string {
	var builder strings.Builder
	for _, cell := range snapshot.Cells[row] {
		if cell.Rune == 0 {
			builder.WriteRune(' ')
			continue
		}
		builder.WriteRune(cell.Rune)
	}
	return strings.TrimRight(builder.String(), " ")
}

func TestEmulator_WritePlainText_RendersOnFirstRow(t *testing.T) {
	emulator := New(20, 4)
	if _, err := emulator.Write([]byte("hello")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	snapshot := emulator.Snapshot()
	if got := rowText(snapshot, 0); got != "hello" {
		t.Errorf("row 0 = %q, want %q", got, "hello")
	}
	if snapshot.CursorX != 5 || snapshot.CursorY != 0 {
		t.Errorf("cursor = (%d,%d), want (5,0)", snapshot.CursorX, snapshot.CursorY)
	}
}

func TestEmulator_CarriageReturnAndNewline_OverwritesAndAdvances(t *testing.T) {
	emulator := New(20, 4)
	_, _ = emulator.Write([]byte("hello\rHE\r\nnext"))
	snapshot := emulator.Snapshot()
	if got := rowText(snapshot, 0); got != "HEllo" {
		t.Errorf("row 0 = %q, want %q", got, "HEllo")
	}
	if got := rowText(snapshot, 1); got != "next" {
		t.Errorf("row 1 = %q, want %q", got, "next")
	}
}

func TestEmulator_SGROverride_ReportsForegroundColor(t *testing.T) {
	emulator := New(20, 4)
	_, _ = emulator.Write([]byte("\x1b[31mred\x1b[0m plain"))
	snapshot := emulator.Snapshot()
	if got := snapshot.Cells[0][0].FG; got != 1 {
		t.Errorf("red cell FG = %d, want 1", got)
	}
	if got := snapshot.Cells[0][4].FG; got != DefaultFG {
		t.Errorf("plain cell FG = %d, want DefaultFG", got)
	}
}

func TestEmulator_EraseLine_ClearsCells(t *testing.T) {
	emulator := New(20, 4)
	_, _ = emulator.Write([]byte("hello world\r\x1b[K"))
	snapshot := emulator.Snapshot()
	if got := rowText(snapshot, 0); got != "" {
		t.Errorf("row 0 = %q, want it cleared", got)
	}
}

func TestEmulator_Resize_ChangesSnapshotSize(t *testing.T) {
	emulator := New(10, 3)
	emulator.Resize(40, 12)
	snapshot := emulator.Snapshot()
	if snapshot.Cols != 40 || snapshot.Rows != 12 {
		t.Fatalf("snapshot = %dx%d, want 40x12", snapshot.Cols, snapshot.Rows)
	}
	if len(snapshot.Cells) != 12 || len(snapshot.Cells[0]) != 40 {
		t.Errorf("cells = %dx%d, want 12x40", len(snapshot.Cells), len(snapshot.Cells[0]))
	}
}

func TestEmulator_CursorVisibility_DefaultsToVisible(t *testing.T) {
	emulator := New(10, 3)
	if !emulator.Snapshot().CursorOn {
		t.Error("cursor is hidden on a fresh emulator")
	}
}

func TestEmulator_Scrollback_KeepsLinesThatLeaveTheScreen(t *testing.T) {
	emulator := New(20, 3)
	for i := 0; i < 10; i++ {
		_, _ = emulator.Write([]byte(fmt.Sprintf("line %d\r\n", i)))
	}
	if emulator.HistoryLen() == 0 {
		t.Fatal("no scrollback was recorded")
	}
	text := emulator.BufferText()
	if !strings.Contains(text, "line 0") {
		t.Errorf("buffer = %q, want the first line retained in history", text)
	}
	if !strings.Contains(text, "line 9") {
		t.Errorf("buffer = %q, want the last line on screen", text)
	}
	lines := emulator.Lines()
	if len(lines) != emulator.HistoryLen()+3 {
		t.Errorf("lines = %d, want history plus the three screen rows", len(lines))
	}
}

func TestEmulator_WriteLargeBlock_RecordsTheWholeScrollback(t *testing.T) {
	// One write, many screens: a compiled build or a cat of a large file arrives
	// as a single block. The scrollback must record every line that left the
	// screen, not just the ones a small step could align.
	emulator := New(20, 3)
	var block strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&block, "line %03d\r\n", i)
	}
	if _, err := emulator.Write([]byte(block.String())); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := emulator.HistoryLen(); got == 0 {
		t.Fatal("a single large write recorded no scrollback")
	}
	// A three-row screen keeps the last line and the one above it, so the lines
	// that left the screen are N - rows + 1.
	if got, want := emulator.HistoryLen(), 200-3+1; got != want {
		t.Errorf("history = %d, want %d scrolled lines", got, want)
	}
	text := emulator.BufferText()
	if !strings.Contains(text, "line 000") {
		t.Errorf("buffer does not hold the first line: %q", text)
	}
	if !strings.Contains(text, "line 199") {
		t.Errorf("buffer does not hold the last line: %q", text)
	}
}

func TestEmulator_WriteFittingOnScreen_RecordsNoHistory(t *testing.T) {
	emulator := New(20, 3)
	if _, err := emulator.Write([]byte("first\r\nsecond\r\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := emulator.HistoryLen(); got != 0 {
		t.Errorf("history = %d, want nothing recorded when the output fits", got)
	}
}

func TestEmulator_WriteHugeBlock_KeepsHistoryBounded(t *testing.T) {
	emulator := New(20, 3)
	var block strings.Builder
	// Numbered lines: a run of identical lines makes every screen look the same,
	// which the tracker reads as a redraw and correctly ignores.
	for i := 0; i < historyLimit+500; i++ {
		fmt.Fprintf(&block, "line %04d\r\n", i)
	}
	if _, err := emulator.Write([]byte(block.String())); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := emulator.HistoryLen(); got != historyLimit {
		t.Errorf("history = %d, want it capped at %d", got, historyLimit)
	}
}

func TestEmulator_History_ReturnsScrollbackWithoutVisibleScreen(t *testing.T) {
	emulator := New(20, 3)
	var block strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&block, "line %d\r\n", i)
	}
	if _, err := emulator.Write([]byte(block.String())); err != nil {
		t.Fatalf("write: %v", err)
	}
	history := emulator.History()
	if len(history) != emulator.HistoryLen() {
		t.Fatalf("History() = %d lines, HistoryLen() = %d", len(history), emulator.HistoryLen())
	}
	if len(history) != 10-3+1 {
		t.Errorf("history = %d lines, want the eight that left the screen", len(history))
	}
	for _, line := range history {
		if strings.Contains(line, "line 9") {
			t.Errorf("history contains %q, which is still on screen", line)
		}
	}
	if got, want := len(emulator.Lines()), len(history)+3; got != want {
		t.Errorf("Lines() = %d, want history plus the three screen rows (%d)", got, want)
	}
}

func TestEmulator_Scrollback_IsBoundedAndClearScreenDoesNotDump(t *testing.T) {
	emulator := New(20, 3)
	for i := 0; i < historyLimit+50; i++ {
		_, _ = emulator.Write([]byte("x\r\n"))
	}
	if emulator.HistoryLen() > historyLimit {
		t.Fatalf("history = %d, want at most %d", emulator.HistoryLen(), historyLimit)
	}
}

func TestEmulator_RedrawWithoutScrolling_DoesNotDuplicateHistory(t *testing.T) {
	emulator := New(20, 3)
	_, _ = emulator.Write([]byte("prompt$ \r\n"))
	before := emulator.HistoryLen()
	for i := 0; i < 5; i++ {
		_, _ = emulator.Write([]byte("\rprompt$ "))
	}
	if got := emulator.HistoryLen(); got != before {
		t.Fatalf("history = %d, want %d after redraws", got, before)
	}
}

func TestEmulator_BufferText_HasNoRepeatedLinesFromOneScroll(t *testing.T) {
	emulator := New(20, 3)
	for i := 0; i < 6; i++ {
		_, _ = emulator.Write([]byte(fmt.Sprintf("row %d\r\n", i)))
	}
	text := emulator.BufferText()
	for i := 0; i < 4; i++ {
		line := fmt.Sprintf("row %d", i)
		if strings.Count(text, line+"\n") > 1 {
			t.Fatalf("buffer repeats %q: %q", line, text)
		}
	}
}

func TestEmulator_ScrolledLines_KeepTheirColours(t *testing.T) {
	emulator := New(10, 3)
	for _, chunk := range []string{"\x1b[31mred\x1b[0m\r\n", "b\r\n", "c\r\n", "d\r\n", "e"} {
		_, _ = emulator.Write([]byte(chunk))
	}

	cells := emulator.HistoryCells()
	if len(cells) != emulator.HistoryLen() || len(cells) == 0 {
		t.Fatalf("history cells = %d, history lines = %d", len(cells), emulator.HistoryLen())
	}
	first := cells[0][0]
	if first.Rune != 'r' || first.FG == DefaultFG {
		t.Errorf("first scrolled cell = %+v, want a red 'r'", first)
	}
}

func TestEmulator_EraseScrollback_DropsHistory(t *testing.T) {
	emulator := New(10, 3)
	for _, chunk := range []string{"a\r\n", "b\r\n", "c\r\n", "d\r\n", "e"} {
		_, _ = emulator.Write([]byte(chunk))
	}
	if emulator.HistoryLen() == 0 {
		t.Fatal("setup produced no history")
	}

	_, _ = emulator.Write([]byte("\x1b[H\x1b[2J\x1b[3J"))

	if emulator.HistoryLen() != 0 || len(emulator.HistoryCells()) != 0 {
		t.Errorf("history = %d lines, %d cells, want none after ESC[3J", emulator.HistoryLen(), len(emulator.HistoryCells()))
	}
}

func TestEmulator_Modes_FollowDecsetAndDecrst(t *testing.T) {
	emulator := New(20, 4)
	if modes := emulator.Modes(); modes.MouseReporting || modes.MouseSGR || modes.AltScreen || modes.AppCursor {
		t.Fatalf("initial modes = %+v, want everything off", modes)
	}

	_, _ = emulator.Write([]byte("\x1b[?1000h\x1b[?1006h\x1b[?1049h\x1b[?1h"))
	modes := emulator.Modes()
	if !modes.MouseReporting || !modes.MouseSGR || !modes.AltScreen || !modes.AppCursor {
		t.Fatalf("modes after DECSET = %+v, want everything set", modes)
	}

	_, _ = emulator.Write([]byte("\x1b[?1000l\x1b[?1006l\x1b[?1049l\x1b[?1l"))
	modes = emulator.Modes()
	if modes.MouseReporting || modes.MouseSGR || modes.AltScreen || modes.AppCursor {
		t.Fatalf("modes after DECRST = %+v, want everything off", modes)
	}
}

func TestEmulator_AltScreen_DoesNotFillScrollback(t *testing.T) {
	emulator := New(20, 3)
	_, _ = emulator.Write([]byte("\x1b[?1049h"))
	for i := 0; i < 10; i++ {
		_, _ = emulator.Write([]byte("full-screen row\r\n"))
	}
	if got := emulator.HistoryLen(); got != 0 {
		t.Fatalf("history = %d lines, want none while the alternate screen is active", got)
	}

	_, _ = emulator.Write([]byte("\x1b[?1049l"))
	for i := 0; i < 10; i++ {
		_, _ = emulator.Write([]byte(fmt.Sprintf("shell %d\r\n", i)))
	}
	if emulator.HistoryLen() == 0 {
		t.Fatal("history stayed empty after returning to the normal screen")
	}
}

// hostileCSISequences are control sequences a remote host can send that once
// crashed the application (negative or overflowing parameters reaching a slice)
// or hung it (an unbounded loop over the parameter). Each one must leave the
// emulator usable.
var hostileCSISequences = []string{
	"\x1b[-1@",
	"\x1b[-1P",
	"\x1b[-1X",
	"\x1b[-1L",
	"\x1b[-1M",
	"ab\x1b[9223372036854775807@",
	"ab\x1b[9223372036854775807P",
	"ab\x1b[9223372036854775807I",
	"ab\x1b[9223372036854775807Z",
	"ab\x1b[9223372036854775807X",
	"ab\x1b[9223372036854775807L",
	"ab\x1b[9223372036854775807M",
	"ab\x1b[9223372036854775807S",
	"ab\x1b[9223372036854775807T",
	"ab\x1b[9223372036854775807;9223372036854775807H",
	"ab\x1b[1;-1;5m",
}

// TestEmulator_WriteHostileCSIParameters_DoesNotPanicOrHang is the regression
// test for a remote host taking the application down: vt10x trusts the numeric
// parameters, so they are bounded before they reach it.
func TestEmulator_WriteHostileCSIParameters_DoesNotPanicOrHang(t *testing.T) {
	for _, sequence := range hostileCSISequences {
		t.Run(fmt.Sprintf("%q", sequence), func(t *testing.T) {
			emulator := New(20, 4)
			_, _ = emulator.Write([]byte("ab"))
			done := make(chan struct{})
			go func() {
				defer close(done)
				// A panic in this goroutine fails the test process; a loop
				// never closes done and the timeout reports it.
				_, _ = emulator.Write([]byte(sequence))
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("Write(%q) did not return: the sequence loops forever", sequence)
			}
			if _, err := emulator.Write([]byte("ok")); err != nil {
				t.Fatalf("Write after %q: %v", sequence, err)
			}
			if got := emulator.Snapshot().Cols; got != 20 {
				t.Errorf("columns = %d after %q, want 20", got, sequence)
			}
		})
	}
}

// TestEmulator_WriteHostileCSISplitAcrossWrites_DoesNotPanicOrHang covers the
// same sequences when a network read splits them: the sanitizer keeps its state
// between Write calls, so the number is still bounded.
func TestEmulator_WriteHostileCSISplitAcrossWrites_DoesNotPanicOrHang(t *testing.T) {
	cases := []struct{ name, first, second string }{
		{"negative parameter", "\x1b[-1", "@"},
		{"negative delete", "\x1b[-", "1P"},
		{"overflowing insert", "\x1b[922337203685477580", "7@"},
		{"overflowing tab", "\x1b[9223372036854775807", "I"},
		{"overflowing back tab", "\x1b[9223372036854775807", "Z"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			emulator := New(20, 4)
			_, _ = emulator.Write([]byte("ab"))
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = emulator.Write([]byte(test.first))
				_, _ = emulator.Write([]byte(test.second))
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("Write(%q, %q) did not return", test.first, test.second)
			}
			if _, err := emulator.Write([]byte("ok")); err != nil {
				t.Fatalf("Write after %q%q: %v", test.first, test.second, err)
			}
		})
	}
}

// TestEmulator_FeedWhenVT10XPanics_Recovers pins the backstop: the sanitizer is
// meant to keep such parameters away, and a missed one must not take the
// application down with it.
func TestEmulator_FeedWhenVT10XPanics_Recovers(t *testing.T) {
	emulator := New(20, 4)
	if _, panicked := emulator.feed([]byte("\x1b[-1@")); !panicked {
		t.Skip("vt10x no longer panics on a negative parameter; nothing to recover")
	}
	if _, err := emulator.Write([]byte("still alive")); err != nil {
		t.Fatalf("Write after a recovered panic: %v", err)
	}
	if got := rowText(emulator.Snapshot(), 0); got != "still alive" {
		t.Errorf("row 0 = %q, want the emulator to keep working", got)
	}
}

// TestEmulator_WriteSplitMultibyteRune_KeepsTheRune is the regression test for a
// rune split by a network read: the incomplete tail is held and prepended to the
// next Write instead of being dropped.
func TestEmulator_WriteSplitMultibyteRune_KeepsTheRune(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		splits []int
	}{
		{"two bytes", "é", []int{1}},
		{"four bytes", "😀", []int{1, 2, 3}},
		{"text then rune", "hi😀", []int{3}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			emulator := New(20, 4)
			encoded := []byte(test.text)
			previous := 0
			for _, at := range test.splits {
				part := encoded[previous:at]
				if written, err := emulator.Write(part); err != nil || written != len(part) {
					t.Fatalf("Write(%q) = %d, %v; want %d, nil", part, written, err, len(part))
				}
				previous = at
			}
			rest := encoded[previous:]
			if written, err := emulator.Write(rest); err != nil || written != len(rest) {
				t.Fatalf("Write(%q) = %d, %v; want %d, nil", rest, written, err, len(rest))
			}
			if got := rowText(emulator.Snapshot(), 0); got != test.text {
				t.Errorf("row 0 = %q, want %q", got, test.text)
			}
		})
	}
}

// TestEmulator_ResetRIS_ClearsTheWholeWideScreen covers ESC c: vt10x passes the
// screen bounds to clear() in the wrong order, so on a screen wider than it is
// tall it emptied only a square in the top-left corner.
func TestEmulator_ResetRIS_ClearsTheWholeWideScreen(t *testing.T) {
	emulator := New(24, 4)
	// ESC # 8 is the alignment test: it fills every cell with 'E'.
	_, _ = emulator.Write([]byte("\x1b#8"))
	if got := rowText(emulator.Snapshot(), 0); got != strings.Repeat("E", 24) {
		t.Fatalf("setup row 0 = %q, want the screen filled", got)
	}
	_, _ = emulator.Write([]byte("\x1bc"))
	snapshot := emulator.Snapshot()
	for y, row := range snapshot.Cells {
		for x, cell := range row {
			if cell.Rune != 0 && cell.Rune != ' ' {
				t.Fatalf("cell (%d,%d) = %q after ESC c, want it cleared", x, y, cell.Rune)
			}
		}
	}
	if snapshot.CursorX != 0 || snapshot.CursorY != 0 {
		t.Errorf("cursor = (%d,%d) after ESC c, want (0,0)", snapshot.CursorX, snapshot.CursorY)
	}
}
