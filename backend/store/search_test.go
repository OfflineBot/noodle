package store

import "testing"

func TestFTSQueryQuotesTerms(t *testing.T) {
	cases := map[string]string{
		"normalform":        `"normalform"`,
		"  dea   automat  ": `"dea" "automat"`,
		`broken" OR 1=1`:    `"broken" "OR" "1=1"`,
		"":                  "",
	}
	for input, want := range cases {
		if got := ftsQuery(input); got != want {
			t.Errorf("ftsQuery(%q) = %q, want %q", input, got, want)
		}
	}
}
