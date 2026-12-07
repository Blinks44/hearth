//go:build linux

package ops

import "testing"

func TestParseCapEffHasNetBind(t *testing.T) {
	tests := []struct {
		name   string
		status string
		want   bool
	}{
		{
			name:   "zero caps",
			status: "Name:\thearth\nCapPrm:\t0000000000000000\nCapEff:\t0000000000000000\n",
			want:   false,
		},
		{
			name:   "cap_net_bind_service only",
			status: "Name:\thearth\nCapEff:\t0000000000000400\n",
			want:   true,
		},
		{
			name:   "full root caps",
			status: "Name:\thearth\nCapEff:\t000001ffffffffff\n",
			want:   true,
		},
		{
			name:   "other cap bit set",
			status: "Name:\thearth\nCapEff:\t0000000000000200\n",
			want:   false,
		},
		{
			name:   "missing CapEff",
			status: "Name:\thearth\n",
			want:   false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseCapEffHasNetBind(tc.status); got != tc.want {
				t.Fatalf("parseCapEffHasNetBind() = %v, want %v", got, tc.want)
			}
		})
	}
}
