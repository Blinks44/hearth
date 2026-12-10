package docker

import (
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "0B", want: 0},
		{in: "512B", want: 512},
		{in: "769.4MB", want: 769400000},
		{in: "512 MiB", want: 512 * 1024 * 1024},
		{in: "2.094e+08B", want: 209400000},
		{in: "1.5e+03kB", want: 1500000},
		{in: "-2.094e+08B", wantErr: true},
		{in: "-10MB", wantErr: true},
		{in: "not-a-size", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tt := range tests {
		got, err := ParseSize(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseSize(%q) = %d, want error", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseSize(%q) unexpected err: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseSize(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestParseClampedSize(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "769.4MB", want: 769400000},
		{in: "-2.094e+08B", want: 0},
		{in: "-512B", want: 0},
		{in: "-12.4MB", want: 0},
		{in: "-garbage", wantErr: true},
	}
	for _, tt := range tests {
		got, err := ParseClampedSize(tt.in)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseClampedSize(%q) = %d, want error", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseClampedSize(%q) unexpected err: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseClampedSize(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestReadUsageClampsNegativeSizes(t *testing.T) {
	var r run.Fake
	args := []string{colima.Docker, "--host", colima.Endpoint, "system", "df", "--format", "{{json .}}"}
	r.Stdout(
		`{"Type":"Images","TotalCount":"5","Active":"2","Size":"-2.094e+08B","Reclaimable":"-1.2e+07B (0%)"}`+"\n"+
			`{"Type":"Containers","TotalCount":"2","Active":"1","Size":"4MB","Reclaimable":"1MB (25%)"}`+"\n",
		args...,
	)
	got, err := ReadUsage(t.Context(), &r, nil, colima)
	if err != nil {
		t.Fatalf("ReadUsage failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2", len(got))
	}
	if got[0].Type != "Images" || got[0].Bytes != 0 || got[0].Reclaimable != 0 {
		t.Errorf("Images row = %+v, want Bytes=0 Reclaimable=0", got[0])
	}
	if got[1].Type != "Containers" || got[1].Bytes != 4000000 || got[1].Reclaimable != 1000000 {
		t.Errorf("Containers row = %+v, want Bytes=4000000 Reclaimable=1000000", got[1])
	}
}
