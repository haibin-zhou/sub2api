//go:build linux || darwin || freebsd || netbsd || openbsd

package graceful

import "testing"

func TestIsLegacyVersionBanner(t *testing.T) {
	for out, want := range map[string]bool{
		"2026/12/15 Habifying 0.2.28-gr25 (commit: 4bdf09e77)": true,
		"2026/12/15 Sub2API 0.2.28 (commit: abc)":              true,
		"some other tool 1.0":                                  false,
		"":                                                     false,
	} {
		if got := isLegacyVersionBanner(out); got != want {
			t.Errorf("isLegacyVersionBanner(%q) = %v, want %v", out, got, want)
		}
	}
}
