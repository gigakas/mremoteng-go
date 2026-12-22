---
timestamp: 2026-12-12T19:08:25Z
agent: opencode-6
files:
  - internal/terminal/sanitize.go
  - internal/terminal/sanitize_test.go
  - internal/terminal/terminal.go
  - internal/terminal/terminal_test.go
  - internal/protocol/serial/serial.go
  - internal/protocol/serial/serial_test.go
---

Bound terminal escape parameters, hold split UTF-8 runes, clear the wide screen on reset and release serial ports on close

Audit R9 (terminal and serial). A remote host could crash the application with ESC[-1@, ESC[-1P or an overflowing insert/delete, and hang it with ESC[<huge>I or Z: vt10x trusts CSI numeric parameters. internal/terminal now sanitizes CSI parameters before they reach vt10x, dropping negative signs and saturating values at twice the screen size (floor 4096, which keeps DEC private modes such as 1049, 2004 and 2026 intact); the parse state lives in the sanitizer, so a sequence split across Write calls is rewritten as a whole, and a recovered panic around the vt10x Write is the backstop. A multibyte rune split across two writes was dropped because vt10x cannot decode a partial rune; the incomplete tail is now held and prepended to the next write, and Write still reports len(p) consumed. ESC c (RIS) cleared only a square in the top-left corner of a screen wider than it is tall because vt10x passes the screen bounds to clear() in the wrong order; the sanitizer follows it with ESC[2J. The serial port was opened in blocking mode because file.Fd() switches the descriptor, so Read stayed in the kernel after Close and took the bytes of the next session; the port is opened with O_NONBLOCK and the termios ioctl runs through SyscallConn().Control, so Close interrupts a pending Read. Regression tests: hostile and split CSI sequences, a split 2- and 4-byte rune, a wide-screen reset, the panic backstop and a pty test asserting Close unblocks Read.
