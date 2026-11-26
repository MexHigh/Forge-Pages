package main

import "testing"

func TestParseSize(t *testing.T) {
	good := map[string]int64{
		"20971520": 20971520, "1": 1, "1K": 1 << 10, "20M": 20 << 20, "10G": 10 << 30, "1T": 1 << 40,
		"10g": 10 << 30, " 5 MB ": 5 << 20, "10GiB": 10 << 30, "512KiB": 512 << 10, "7b": 7,
	}
	for in, want := range good {
		got, err := parseSize(in)
		if err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", "G", "abc", "-1", "0", "0G", "1.5G", "10X", "99999999999T", "9223372036854775808"} {
		if got, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) = %d, want an error", in, got)
		}
	}
}
