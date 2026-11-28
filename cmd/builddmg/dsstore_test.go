package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBinaryPlistEncodesAllSupportedTypes(t *testing.T) {
	t.Parallel()

	raw := []byte{0x01, 0x02, 0x03, 0x04, 0xfe, 0xff}
	got := binaryPlist(map[string]any{
		"flagTrue":  true,
		"flagFalse": false,
		"smallInt":  2,
		"negInt":    -5,
		"floatVal":  128.0,
		"asciiStr":  "none",
		"unicode":   "Hearth · Установка",
		"blobData":  raw,
	})

	if !bytes.HasPrefix(got, []byte("bplist00")) {
		t.Fatalf("missing bplist00 magic header: %q", got[:min(8, len(got))])
	}
	if !bytes.Contains(got, raw) {
		t.Fatalf("encoded binary plist does not contain raw []byte payload")
	}
	if len(got) < 40 {
		t.Fatalf("encoded binary plist unexpectedly short: %d bytes", len(got))
	}
}

func TestEncodeAliasV2Structure(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	got := encodeAliasV2(aliasParams{
		volumeName:       "Hearth",
		volumeCreated:    created,
		parentDirName:    ".background",
		parentDirCNID:    42,
		fileName:         "background.tiff",
		fileCNID:         43,
		fileCreated:      created,
		posixRelPath:     ".background/background.tiff",
		volumeMountPoint: "/Volumes/Hearth",
	})

	if len(got) <= 150 {
		t.Fatalf("alias record too short: %d bytes", len(got))
	}
	if len(got)%2 != 0 {
		t.Fatalf("alias record length must be even, got %d", len(got))
	}

	be := binary.BigEndian
	if size := int(be.Uint16(got[4:6])); size != len(got) {
		t.Fatalf("header size field = %d, want %d", size, len(got))
	}
	if ver := be.Uint16(got[6:8]); ver != 2 {
		t.Fatalf("version = %d, want 2", ver)
	}
	if sig := string(got[42:44]); sig != "H+" {
		t.Fatalf("volume signature = %q, want %q", sig, "H+")
	}
	if volLen := int(got[10]); volLen != len("Hearth") || string(got[11:11+volLen]) != "Hearth" {
		t.Fatalf("volume name mismatch: len=%d val=%q", volLen, got[11:11+volLen])
	}
	if parentCNID := be.Uint32(got[46:50]); parentCNID != 42 {
		t.Fatalf("parentDirCNID = %d, want 42", parentCNID)
	}
	if fileCNID := be.Uint32(got[114:118]); fileCNID != 43 {
		t.Fatalf("fileCNID = %d, want 43", fileCNID)
	}

	// Walk tagged extra fields from byte 150 and verify end marker (-1).
	seenTags := map[int16][]byte{}
	off := 150
	for off+4 <= len(got) {
		tag := int16(be.Uint16(got[off : off+2]))
		n := int(be.Uint16(got[off+2 : off+4]))
		off += 4
		if tag == -1 {
			if n != 0 {
				t.Fatalf("end marker tag length = %d, want 0", n)
			}
			break
		}
		if off+n > len(got) {
			t.Fatalf("tag %d length %d overruns buffer (off=%d len=%d)", tag, n, off, len(got))
		}
		seenTags[tag] = got[off : off+n]
		off += n
		if n%2 != 0 {
			off++
		}
	}
	if off != len(got) {
		t.Fatalf("trailing bytes after end marker: off=%d len=%d", off, len(got))
	}

	if string(seenTags[0]) != ".background" {
		t.Errorf("tag 0 (parent dir) = %q, want %q", seenTags[0], ".background")
	}
	if string(seenTags[18]) != ".background/background.tiff" {
		t.Errorf("tag 18 (posix path) = %q, want %q", seenTags[18], ".background/background.tiff")
	}
	if string(seenTags[19]) != "/Volumes/Hearth" {
		t.Errorf("tag 19 (mount point) = %q, want %q", seenTags[19], "/Volumes/Hearth")
	}
	if _, ok := seenTags[14]; !ok {
		t.Error("missing tag 14 (UTF-16 filename)")
	}
	if _, ok := seenTags[15]; !ok {
		t.Error("missing tag 15 (UTF-16 volume name)")
	}
}

func TestDMGRecordsAndDSStore(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		alias   []byte
		wantKey bool
	}{
		{name: "without background alias", alias: nil, wantKey: false},
		{name: "with background alias", alias: []byte("fake-alias-bytes"), wantKey: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			records := dmgRecords("Hearth.app", tc.alias)
			data, err := dsStore(records)
			if err != nil {
				t.Fatalf("dsStore() error = %v", err)
			}
			if len(data) != 4+0x4000 {
				t.Fatalf("dsStore length = %d, want %d", len(data), 4+0x4000)
			}
			if string(data[4:8]) != "Bud1" {
				t.Fatalf("magic = %q, want Bud1", data[4:8])
			}
			if !bytes.Contains(data, []byte("DSDB")) {
				t.Fatal("missing DSDB root block")
			}

			hasAliasKey := bytes.Contains(data, []byte("backgroundImageAlias"))
			if hasAliasKey != tc.wantKey {
				t.Fatalf("contains backgroundImageAlias = %v, want %v", hasAliasKey, tc.wantKey)
			}
			if tc.wantKey && !bytes.Contains(data, tc.alias) {
				t.Fatal("missing alias payload inside icvp blob")
			}
		})
	}
}

func TestWriteDSStore(t *testing.T) {
	t.Parallel()

	dst := filepath.Join(t.TempDir(), ".DS_Store")
	if err := writeDSStore(dst, "Hearth.app", []byte("alias")); err != nil {
		t.Fatalf("writeDSStore() error = %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat .DS_Store: %v", err)
	}
	if info.Size() != 4+0x4000 {
		t.Fatalf("file size = %d, want %d", info.Size(), 4+0x4000)
	}
}
