package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// macEpochOffset is the number of seconds between 1904-01-01 00:00:00 UTC
// (classic Mac HFS epoch) and 1970-01-01 00:00:00 UTC (Unix epoch).
const macEpochOffset = 2082844800

// Layout constants matching the Hearth macOS DMG background (660x400 pt).
const (
	dmgWindowX      = 200
	dmgWindowY      = 400 // bottom-left corner, from the bottom of the screen
	dmgWindowWidth  = 660
	dmgWindowHeight = 428 // 400pt content + 28pt Finder titlebar
	dmgIconSize     = 128
	dmgTextSize     = 13
	dmgAppX         = 180
	dmgAppY         = 212
	dmgAppsX        = 480
	dmgAppsY        = 216
)

// dsRecord is one .DS_Store record: a property (code) of a file in the folder,
// or of the folder itself when name is ".".
type dsRecord struct {
	name  string
	code  string // four characters
	kind  string // "long", "blob", or "type"
	value []byte // big-endian number, blob bytes, or four-character type
}

func dsLong(name, code string, v uint32) dsRecord {
	return dsRecord{name, code, "long", binary.BigEndian.AppendUint32(nil, v)}
}

func dsBlob(name, code string, b []byte) dsRecord {
	return dsRecord{name, code, "blob", b}
}

// dsIconLocation places the center of a file's icon, in points from the
// top-left corner of the window content area.
func dsIconLocation(name string, x, y int) dsRecord {
	b := binary.BigEndian.AppendUint32(nil, uint32(x))
	b = binary.BigEndian.AppendUint32(b, uint32(y))
	b = append(b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 0)
	return dsBlob(name, "Iloc", b)
}

func (r dsRecord) encode(b []byte) []byte {
	name := utf16.Encode([]rune(r.name))
	b = binary.BigEndian.AppendUint32(b, uint32(len(name)))
	for _, u := range name {
		b = binary.BigEndian.AppendUint16(b, u)
	}
	b = append(b, r.code...)
	b = append(b, r.kind...)
	if r.kind == "blob" {
		b = binary.BigEndian.AppendUint32(b, uint32(len(r.value)))
	}
	return append(b, r.value...)
}

// dsStore encodes a .DS_Store file holding records in a single B-tree leaf.
func dsStore(records []dsRecord) ([]byte, error) {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b dsRecord) int {
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.code, b.code)
	})

	node := binary.BigEndian.AppendUint32(nil, 0) // leaf: no child pointer
	node = binary.BigEndian.AppendUint32(node, uint32(len(records)))
	for _, r := range records {
		node = r.encode(node)
	}
	const pageSize = 0x1000
	if len(node) > pageSize {
		return nil, fmt.Errorf(".DS_Store records need %d bytes, more than one page (%d)", len(node), pageSize)
	}

	const (
		dsdbAddr = 0x20   // block 1, 2^5 bytes
		rootAddr = 0x800  // block 0, 2^11 bytes
		nodeAddr = 0x2000 // block 2, 2^13 bytes
	)
	file := make([]byte, 4+0x4000)
	file[3] = 1
	mem := file[4:]
	be := binary.BigEndian

	copy(mem, "Bud1")
	be.PutUint32(mem[4:], rootAddr)
	be.PutUint32(mem[8:], 0x800)
	be.PutUint32(mem[12:], rootAddr)
	copy(mem[16:], []byte{0, 0, 0x10, 0x0c, 0, 0, 0, 0x87, 0, 0, 0x20, 0x0b, 0, 0, 0, 0})

	be.PutUint32(mem[dsdbAddr:], 2) // root node: block 2
	be.PutUint32(mem[dsdbAddr+4:], 0)
	be.PutUint32(mem[dsdbAddr+8:], uint32(len(records)))
	be.PutUint32(mem[dsdbAddr+12:], 1)
	be.PutUint32(mem[dsdbAddr+16:], pageSize)

	root := mem[rootAddr:]
	be.PutUint32(root, 3) // blocks
	for i, addr := range []uint32{rootAddr | 11, dsdbAddr | 5, nodeAddr | 13} {
		be.PutUint32(root[8+4*i:], addr)
	}
	p := 8 + 256*4
	be.PutUint32(root[p:], 1)
	root[p+4] = 4
	copy(root[p+5:], "DSDB")
	be.PutUint32(root[p+9:], 1)
	p += 13
	for width := range 32 {
		if width < 6 || width == 11 || width == 13 || width == 31 {
			p += 4
			continue
		}
		be.PutUint32(root[p:], 1)
		be.PutUint32(root[p+4:], 1<<width)
		p += 8
	}

	copy(mem[nodeAddr:], node)
	return file, nil
}

// binaryPlist encodes a flat dictionary of bool, int, float64, string, and
// []byte values as an Apple binary property list (bplist00).
func binaryPlist(dict map[string]any) []byte {
	keys := make([]string, 0, len(dict))
	for k := range dict {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	type scalar struct {
		kind  string
		value any
	}
	objs := []any{dict}
	refs := map[scalar]int{}
	ref := func(v any) int {
		if b, ok := v.([]byte); ok {
			k := scalar{"[]byte", string(b)}
			if i, exists := refs[k]; exists {
				return i
			}
			refs[k] = len(objs)
			objs = append(objs, b)
			return len(objs) - 1
		}
		k := scalar{fmt.Sprintf("%T", v), v}
		if i, ok := refs[k]; ok {
			return i
		}
		refs[k] = len(objs)
		objs = append(objs, v)
		return len(objs) - 1
	}

	keyRefs := make([]int, len(keys))
	for i, k := range keys {
		keyRefs[i] = ref(k)
	}
	valRefs := make([]int, len(keys))
	for i, k := range keys {
		valRefs[i] = ref(dict[k])
	}

	sizeOf := func(n int) int {
		switch v := uint64(n); {
		case v < 1<<8:
			return 1
		case v < 1<<16:
			return 2
		case v < 1<<32:
			return 4
		}
		return 8
	}
	putUint := func(b []byte, v uint64, size int) []byte {
		for i := size - 1; i >= 0; i-- {
			b = append(b, byte(v>>(8*i)))
		}
		return b
	}
	refSize := sizeOf(len(objs))
	appendInt := func(b []byte, v int) []byte {
		switch {
		case v < 0:
			return putUint(append(b, 0x13), uint64(v), 8)
		case v < 1<<8:
			return append(b, 0x10, byte(v))
		case v < 1<<16:
			return putUint(append(b, 0x11), uint64(v), 2)
		case int64(v) < 1<<32:
			return putUint(append(b, 0x12), uint64(v), 4)
		}
		return putUint(append(b, 0x13), uint64(v), 8)
	}
	appendSize := func(b []byte, marker byte, n int) []byte {
		if n < 15 {
			return append(b, marker|byte(n))
		}
		return appendInt(append(b, marker|0xf), n)
	}

	var buf bytes.Buffer
	buf.WriteString("bplist00")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = buf.Len()
		var b []byte
		switch v := o.(type) {
		case map[string]any:
			b = appendSize(b, 0xd0, len(keys))
			for _, r := range keyRefs {
				b = putUint(b, uint64(r), refSize)
			}
			for _, r := range valRefs {
				b = putUint(b, uint64(r), refSize)
			}
		case bool:
			b = []byte{0x08}
			if v {
				b[0] = 0x09
			}
		case int:
			b = appendInt(b, v)
		case float64:
			b = putUint([]byte{0x23}, math.Float64bits(v), 8)
		case string:
			if isASCII(v) {
				b = append(appendSize(b, 0x50, len(v)), v...)
			} else {
				u := utf16.Encode([]rune(v))
				b = appendSize(b, 0x60, len(u))
				for _, c := range u {
					b = binary.BigEndian.AppendUint16(b, c)
				}
			}
		case []byte:
			b = append(appendSize(b, 0x40, len(v)), v...)
		default:
			panic(fmt.Sprintf("binaryPlist: unsupported %T", o))
		}
		buf.Write(b)
	}

	tableOffset := buf.Len()
	offsetSize := sizeOf(tableOffset)
	var trailer []byte
	for _, off := range offsets {
		trailer = putUint(trailer, uint64(off), offsetSize)
	}
	trailer = append(trailer, 0, 0, 0, 0, 0, 0, byte(offsetSize), byte(refSize))
	trailer = putUint(trailer, uint64(len(objs)), 8)
	trailer = putUint(trailer, 0, 8) // top object index
	trailer = putUint(trailer, uint64(tableOffset), 8)
	buf.Write(trailer)
	return buf.Bytes()
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// aliasParams holds filesystem metadata needed to encode a macOS Carbon
// AliasRecord v2 pointing to a background image inside a mounted DMG volume.
type aliasParams struct {
	volumeName       string
	volumeCreated    time.Time
	parentDirName    string // e.g. ".background"
	parentDirCNID    uint32
	fileName         string // e.g. "background.tiff"
	fileCNID         uint32
	fileCreated      time.Time
	posixRelPath     string // e.g. ".background/background.tiff"
	volumeMountPoint string // e.g. "/Volumes/Hearth"
}

func macTimestamp(t time.Time) uint32 {
	if t.IsZero() {
		return 0
	}
	sec := t.Unix() + macEpochOffset
	if sec < 0 {
		return 0
	}
	return uint32(sec)
}

func appendAliasTag(b []byte, tag int16, data []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(tag))
	b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
	b = append(b, data...)
	if len(data)%2 != 0 {
		b = append(b, 0)
	}
	return b
}

func encodeUTF16WithLen(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := binary.BigEndian.AppendUint16(nil, uint16(len(u)))
	for _, c := range u {
		b = binary.BigEndian.AppendUint16(b, c)
	}
	return b
}

// encodeAliasV2 encodes a macOS Carbon AliasRecord v2 for Finder's
// icvp["backgroundImageAlias"] field.
func encodeAliasV2(p aliasParams) []byte {
	const headerSize = 150
	header := make([]byte, headerSize)
	be := binary.BigEndian

	// Bytes 0..3: appInfo (0)
	// Bytes 4..5: total size (patched after tags)
	be.PutUint16(header[6:8], 2)  // version 2
	be.PutUint16(header[8:10], 0) // kind: file

	volName := p.volumeName
	if len(volName) > 27 {
		volName = volName[:27]
	}
	header[10] = byte(len(volName))
	copy(header[11:38], volName)

	be.PutUint32(header[38:42], macTimestamp(p.volumeCreated))
	copy(header[42:44], "H+")      // HFS+/APFS volume signature
	be.PutUint16(header[44:46], 5) // ejectable / disk image
	be.PutUint32(header[46:50], p.parentDirCNID)

	fileName := p.fileName
	if len(fileName) > 63 {
		fileName = fileName[:63]
	}
	header[50] = byte(len(fileName))
	copy(header[51:114], fileName)

	be.PutUint32(header[114:118], p.fileCNID)
	be.PutUint32(header[118:122], macTimestamp(p.fileCreated))
	// Bytes 122..129: file type & creator (0)
	be.PutUint16(header[130:132], 0xffff)     // nlvlFrom = -1
	be.PutUint16(header[132:134], 0xffff)     // nlvlTo = -1
	be.PutUint32(header[134:138], 0x00000d02) // volume attributes
	// Bytes 138..149: fsID (0) + reserved (0)

	out := header
	if p.parentDirName != "" {
		out = appendAliasTag(out, 0, []byte(p.parentDirName))
	}
	if p.parentDirCNID != 0 {
		out = appendAliasTag(out, 1, binary.BigEndian.AppendUint32(nil, p.parentDirCNID))
	}
	if p.volumeName != "" && p.parentDirName != "" && p.fileName != "" {
		carbonPath := p.volumeName + ":" + p.parentDirName + ":" + p.fileName
		out = appendAliasTag(out, 2, []byte(carbonPath))
	}
	out = appendAliasTag(out, 14, encodeUTF16WithLen(p.fileName))
	out = appendAliasTag(out, 15, encodeUTF16WithLen(p.volumeName))
	if p.posixRelPath != "" {
		out = appendAliasTag(out, 18, []byte(p.posixRelPath))
	}
	if p.volumeMountPoint != "" {
		out = appendAliasTag(out, 19, []byte(p.volumeMountPoint))
	}
	out = appendAliasTag(out, -1, nil)

	be.PutUint16(out[4:6], uint16(len(out)))
	return out
}

// dmgRecords builds the .DS_Store records for the Hearth DMG Finder window.
// When bgAlias is non-empty, Finder renders the background image referenced by
// bgAlias (backgroundType = 2).
func dmgRecords(appName string, bgAlias []byte) []dsRecord {
	bwsp := map[string]any{
		"ShowStatusBar":         false,
		"WindowBounds":          fmt.Sprintf("{{%d, %d}, {%d, %d}}", dmgWindowX, dmgWindowY, dmgWindowWidth, dmgWindowHeight),
		"ContainerShowSidebar":  false,
		"PreviewPaneVisibility": false,
		"SidebarWidth":          180,
		"ShowTabView":           false,
		"ShowToolbar":           false,
		"ShowPathbar":           false,
		"ShowSidebar":           false,
	}
	icvp := map[string]any{
		"viewOptionsVersion":   1,
		"backgroundType":       0,
		"backgroundColorRed":   0.988,
		"backgroundColorGreen": 0.984,
		"backgroundColorBlue":  0.976,
		"gridOffsetX":          0.0,
		"gridOffsetY":          0.0,
		"gridSpacing":          100.0,
		"arrangeBy":            "none",
		"showIconPreview":      false,
		"showItemInfo":         false,
		"labelOnBottom":        true,
		"textSize":             float64(dmgTextSize),
		"iconSize":             float64(dmgIconSize),
		"scrollPositionX":      0.0,
		"scrollPositionY":      0.0,
	}
	if len(bgAlias) > 0 {
		icvp["backgroundType"] = 2
		icvp["backgroundImageAlias"] = bgAlias
	}
	return []dsRecord{
		dsLong(".", "vSrn", 1),
		dsBlob(".", "bwsp", binaryPlist(bwsp)),
		dsBlob(".", "icvp", binaryPlist(icvp)),
		{".", "icvl", "type", []byte("icnv")},
		dsIconLocation(appName, dmgAppX, dmgAppY),
		dsIconLocation("Applications", dmgAppsX, dmgAppsY),
	}
}

func writeDSStore(path, appName string, bgAlias []byte) error {
	data, err := dsStore(dmgRecords(appName, bgAlias))
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
