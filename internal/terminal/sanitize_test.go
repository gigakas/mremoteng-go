package terminal

import "testing"

// sanitizerCases are input streams and the bytes vt10x must see for them.
var sanitizerCases = []struct {
	name  string
	input string
	want  string
}{
	{"plain text", "hello", "hello"},
	{"colour sequence", "\x1b[1;31mred\x1b[0m", "\x1b[1;31mred\x1b[0m"},
	{"private mode", "\x1b[?1049h", "\x1b[?1049h"},
	{"mouse modes", "\x1b[?1000h\x1b[?1006h", "\x1b[?1000h\x1b[?1006h"},
	{"parameter at the limit", "\x1b[4096S", "\x1b[4096S"},
	{"negative parameter", "\x1b[-1@", "\x1b[1@"},
	{"negative parameter in a list", "\x1b[1;-1;5m", "\x1b[1;1;5m"},
	{"overflowing parameter", "\x1b[9223372036854775807I", "\x1b[922I"},
	{"parameter past the limit", "\x1b[4097S", "\x1b[409S"},
	{"reset", "\x1b" + "c", "\x1b" + "c\x1b[2J"},
	{"reset after text", "x\x1b" + "c", "x\x1b" + "c\x1b[2J"},
	{"device attributes", "\x1b[1;2" + "c", "\x1b[1;2" + "c"},
}

// TestEscapeSanitizer_Sanitize_BoundsOnlyHostileParameters keeps the rewrite
// from touching the sequences a terminal uses normally.
func TestEscapeSanitizer_Sanitize_BoundsOnlyHostileParameters(t *testing.T) {
	for _, test := range sanitizerCases {
		t.Run(test.name, func(t *testing.T) {
			var sanitizer escapeSanitizer
			if got := string(sanitizer.sanitize([]byte(test.input), minEscapeParam)); got != test.want {
				t.Errorf("sanitize(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

// TestEscapeSanitizer_SanitizeByteByByte_MatchesOneWrite covers the split
// sequence: the sanitizer keeps its state, so byte-at-a-time input produces the
// same rewrite as the whole sequence in one write.
func TestEscapeSanitizer_SanitizeByteByByte_MatchesOneWrite(t *testing.T) {
	for _, test := range sanitizerCases {
		t.Run(test.name, func(t *testing.T) {
			var whole escapeSanitizer
			want := whole.sanitize([]byte(test.input), minEscapeParam)
			var split escapeSanitizer
			got := make([]byte, 0, len(test.input))
			for index := 0; index < len(test.input); index++ {
				got = append(got, split.sanitize([]byte{test.input[index]}, minEscapeParam)...)
			}
			if string(got) != string(want) {
				t.Errorf("byte-at-a-time = %q, want %q", got, want)
			}
		})
	}
}
