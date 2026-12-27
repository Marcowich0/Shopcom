package mcpserver

import (
	"testing"
)

func TestKroner(t *testing.T) {
	for s, want := range map[string]int64{"349.95": 34995, "349,95": 34995, "349": 34900, "0.5": 50, " 12.00 ": 1200} {
		got, err := parseKroner(s)
		if err != nil || got == nil || *got != want {
			t.Errorf("%q: %v, %v", s, got, err)
		}
	}
	if got, err := parseKroner(""); got != nil || err != nil {
		t.Error(got, err)
	}
	for _, s := range []string{"1.299", "1.299,00", "1,299.00", "-5", "+5", "abc", ".95", "12.", "349.95 kr", "99999999999999999999", "1e3"} {
		if got, err := parseKroner(s); err == nil {
			t.Errorf("%q became %d", s, *got)
		}
	}
	for ore, want := range map[int64]string{34995: "349.95 kr", 5: "0.05 kr", 0: "0.00 kr", -150: "-1.50 kr"} {
		if got := kroner(ore); got != want {
			t.Errorf("%d: %s", ore, got)
		}
	}
}
