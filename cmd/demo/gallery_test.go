package main

import (
	"strings"
	"testing"
)

func TestNewGalleryModel(t *testing.T) {
	cases := []struct {
		name    string
		splash  string
		theme   string
		wantEff string
		wantErr string
	}{
		{"empty", "", "", "crt", ""},
		{"random", "random", "", "crt", ""},
		{"none with spaces", " none ", "", "crt", ""},
		{"off uppercase", "OFF", "", "crt", ""},
		{"named splash", "warp", "", "warp", ""},
		{"named theme", "laser", "classic", "laser", ""},
		{"unknown splash", "bogus", "", "", "unknown splash"},
		{"unknown theme", "", "bogus", "", "unknown theme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := newGalleryModel(tc.splash, tc.theme)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := m.currentEffect().Name(); got != tc.wantEff {
				t.Errorf("effect = %q, want %q", got, tc.wantEff)
			}
			if tc.theme != "" && m.themes[m.themeIx] != tc.theme {
				t.Errorf("theme = %q, want %q", m.themes[m.themeIx], tc.theme)
			}
		})
	}
}
