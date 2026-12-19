package app

import "testing"

func TestWrongCopyLength(t *testing.T) {
	cases := map[string]float64{"2:04:18": 124.3, "58:03": 58.05, "0:22:00": 22, "": 0, "x:10": 0}
	for in, want := range cases {
		if got := parseRunTime(in); got < want-0.1 || got > want+0.1 {
			t.Fatalf("%q: %v want %v", in, got, want)
		}
	}
	if !looksTooShort(22, 120) {
		t.Fatal("a 22-minute cartoon isn't a 2-hour film")
	}
	if looksTooShort(110, 120) || looksTooShort(80, 120) {
		t.Fatal("a slightly shorter cut is fine")
	}
	if looksTooShort(10, 30) {
		t.Fatal("short films aren't judged")
	}
	if looksTooShort(0, 120) {
		t.Fatal("unknown length isn't judged")
	}
	if fmtMinutes(124.3) != "2h 04m" || fmtMinutes(22) != "22 min" || fmtMinutes(120) != "2h" {
		t.Fatal(fmtMinutes(124.3), fmtMinutes(22), fmtMinutes(120))
	}
}

func TestPlainReason(t *testing.T) {
	if r := plainReason("Aborted, cannot be completed - https://sabnzbd.org/not-complete"); r != "pieces missing on the news servers (usually taken down)" {
		t.Fatal(r)
	}
	if r := plainReason("Unpacking failed, archive requires a password"); r != "password-protected (a fake)" {
		t.Fatal(r)
	}
}

func TestUnreadableVideo(t *testing.T) {
	if !unreadableVideo("The.BFG.2016.Hybrid.1080p.BluRay.x264-DON: Unable to determine if file is a sample") {
		t.Fatal("broken video")
	}
	if unreadableVideo("Found matching movie via grab history, but release was matched to movie by ID") {
		t.Fatal("other import warnings are left for the import fix")
	}
}
