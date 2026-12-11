package main

import "testing"

func TestFormatDemoText(t *testing.T) {
	got := formatDemoText("ngaSmile ngbSmile! /ngaSmile ngbUnknown <tag> :fire:")
	want := emoteSpan("ngaSmile") + " " + emoteSpan("ngbSmile") +
		"! /ngaSmile ngbUnknown &lt;tag&gt; 🔥"
	if got != want {
		t.Fatalf("formatted message = %q, want %q", got, want)
	}
}

// TestEmojify: known shortnames become their glyph, as the server's
// joypixels pass makes them; anything else is left as typed.
func TestEmojify(t *testing.T) {
	tests := []struct{ in, want string }{
		{"the music :fire:", "the music 🔥"},
		{":nope_not_real: and :fire::fire:", ":nope_not_real: and 🔥🔥"},
		{"time 10:30:00", "time 10:30:00"},
	}
	for _, tt := range tests {
		if got := emojify(tt.in); got != tt.want {
			t.Errorf("emojify(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestIsDebugFlag: every spelling flag accepts for -debug keeps the
// home, and only those.
func TestIsDebugFlag(t *testing.T) {
	for arg, want := range map[string]bool{
		"-debug": true, "--debug": true, "-debug=true": true,
		"-debug=false": false, "--debug=0": false, "debug": false,
		"-debugger": false, "-quiet": false,
	} {
		if got := isDebugFlag(arg); got != want {
			t.Errorf("isDebugFlag(%q) = %v, want %v", arg, got, want)
		}
	}
}
