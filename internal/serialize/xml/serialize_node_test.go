package xml

import "testing"

func TestLowerFirst_VariousInputs_PreserveCharacterCase(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
	}{
		{"capitalized enum", "Rdc9", "rdc9"},
		{"already lowercase", "rdc9", "rdc9"},
		{"empty", "", ""},
		{"single uppercase", "R", "r"},
	}
	for _, c := range cases {
		if got := lowerFirst(c.value); got != c.want {
			t.Errorf("%s: lowerFirst(%q) = %q, want %q", c.name, c.value, got, c.want)
		}
	}
}
