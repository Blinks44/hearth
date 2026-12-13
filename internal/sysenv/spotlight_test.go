package sysenv

import "testing"

func TestIsForbiddenSpotlightRoot(t *testing.T) {
	home := "/Users/alex"
	cases := []struct {
		dir  string
		want bool
	}{
		{"", true},
		{"/", true},
		{"/Users", true},
		{"/Applications", true},
		{"/tmp", true},
		{"/private/tmp", true},
		{"/Users/alex", true},
		{"/Users/alex/Desktop", true},
		{"/Users/alex/Documents", true},
		{"/Users/alex/Downloads", true},
		{"/Users/alex/Library", true},
		{"/Volumes", true},
		{"/Volumes/ExternalSSD", true},
		{"/Volumes/ExternalSSD/code", false},
		{"/Users/alex/Code", false},
		{"/Users/alex/Dev", false},
		{"/Users/alex/Desktop/dev", false},
		{"/Users/alex/Desktop/dev/my", false},
		{"/Users/alex/Projects/api", false},
	}
	for _, tc := range cases {
		if got := IsForbiddenSpotlightRoot(tc.dir, home); got != tc.want {
			t.Errorf("IsForbiddenSpotlightRoot(%q, %q) = %v, want %v", tc.dir, home, got, tc.want)
		}
	}
}

func TestSpotlightPathExcluded(t *testing.T) {
	exclusions := []string{"/Users/alex/Code", "/Users/alex/Desktop/dev/my"}
	cases := []struct {
		dir  string
		want bool
	}{
		{"/Users/alex/Code", true},
		{"/Users/alex/code/hearth", true},
		{"/Users/alex/Code2", false},
		{"/Users/alex/Desktop/dev/my/hearth", true},
		{"/Users/alex/Desktop/dev/work/api", false},
		{"/Users/alex/Desktop/dev", false},
	}
	for _, tc := range cases {
		if got := SpotlightPathExcluded(tc.dir, exclusions); got != tc.want {
			t.Errorf("SpotlightPathExcluded(%q) = %v, want %v", tc.dir, got, tc.want)
		}
	}
}
