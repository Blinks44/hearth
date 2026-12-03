package pkgmgr

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"os"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
)

const maxIconFileBytes = 4 << 20

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// PackageIconKey returns a stable cache key for pkg's local native icon when
// the current OS can potentially provide one, or "" when no native lookup is
// applicable (for example CLI formulae without an installed app bundle).
func PackageIconKey(m inventory.PackageManager, pkg inventory.SystemPackage) string {
	return nativePackageIconKey(m, pkg)
}

// ReadPackageIcon reads a local native icon for pkg from disk (never over the
// network). When ok is true, data holds either SVG bytes (isSVG=true) or
// PNG/bitmap bytes (isSVG=false) ready to be decoded off the UI thread.
func ReadPackageIcon(m inventory.PackageManager, pkg inventory.SystemPackage) (data []byte, isSVG bool, ok bool) {
	return readNativePackageIcon(m, pkg)
}

func readIconFile(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxIconFileBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxIconFileBytes {
		return nil, false
	}
	return data, true
}

// icnsChunkRank prefers crisp 64-128px slots first (matching 2x Retina 26-30pt
// tiles), then larger sizes, then smaller fallbacks.
var icnsChunkRank = map[string]int{
	"ic12": 100, // 64x64@2x / 32@2x
	"ic07": 95,  // 128x128
	"icp6": 90,  // 64x64
	"ic13": 85,  // 256x256 (128@2x)
	"ic08": 80,  // 256x256
	"ic11": 70,  // 32x32 (16@2x)
	"icp5": 65,  // 32x32
	"ic14": 60,  // 512x512 (256@2x)
	"ic09": 55,  // 512x512
	"ic10": 50,  // 1024x1024
	"icp4": 40,  // 16x16
}

// extractICNSPNG extracts the best embedded PNG chunk from a macOS .icns file.
// Modern .icns files store PNG payloads directly for 32px..1024px slots.
func extractICNSPNG(data []byte) ([]byte, bool) {
	if len(data) < 8 || string(data[:4]) != "icns" {
		return nil, false
	}
	var best []byte
	bestRank := -1
	pos := 8
	for pos+8 <= len(data) {
		kindBytes := data[pos : pos+4]
		size := int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
		if size < 8 || pos+size > len(data) {
			break
		}
		payload := data[pos+8 : pos+size]
		pos += size
		if !bytes.HasPrefix(payload, pngMagic) {
			continue
		}
		r := icnsChunkRank[string(kindBytes)]
		if r == 0 {
			r = 10
		}
		if r > bestRank {
			bestRank = r
			best = payload
		}
	}
	if len(best) == 0 {
		return nil, false
	}
	return bytes.Clone(best), true
}

// extractICOPNG extracts the best icon frame from a Windows .ico file as PNG.
// Supports both PNG-encoded frames (Vista+) and 32-bit BGRA DIB frames.
func extractICOPNG(data []byte) ([]byte, bool) {
	if len(data) < 6 {
		return nil, false
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 || count <= 0 || count > 64 || 6+count*16 > len(data) {
		return nil, false
	}
	type entry struct {
		w, h   int
		bpp    int
		offset int
		size   int
	}
	var best entry
	bestScore := -1
	for i := range count {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		size := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if size <= 0 || imgOff < 0 || imgOff+size > len(data) {
			continue
		}
		payload := data[imgOff : imgOff+size]
		isPNG := bytes.HasPrefix(payload, pngMagic)
		if !isPNG && !is32BitDIB(payload, w, h) {
			continue
		}
		// Score prefers >=64px frames closest to 64-128px, and higher bit depth.
		score := bpp
		switch {
		case w >= 64 && w <= 128:
			score += 1000
		case w > 128:
			score += 800
		case w >= 32:
			score += 500
		default:
			score += 200
		}
		if isPNG {
			score += 100
		}
		if score > bestScore {
			bestScore = score
			best = entry{w: w, h: h, bpp: bpp, offset: imgOff, size: size}
		}
	}
	if bestScore < 0 {
		return nil, false
	}
	payload := data[best.offset : best.offset+best.size]
	if bytes.HasPrefix(payload, pngMagic) {
		return bytes.Clone(payload), true
	}
	return decode32BitDIBToPNG(payload, best.w, best.h)
}

func is32BitDIB(payload []byte, w, h int) bool {
	if len(payload) < 40 {
		return false
	}
	hdrSize := int(binary.LittleEndian.Uint32(payload[0:4]))
	bpp := int(binary.LittleEndian.Uint16(payload[14:16]))
	comp := binary.LittleEndian.Uint32(payload[16:20])
	if hdrSize < 40 || bpp != 32 || comp != 0 {
		return false
	}
	return hdrSize+w*h*4 <= len(payload)
}

func decode32BitDIBToPNG(payload []byte, w, h int) ([]byte, bool) {
	if !is32BitDIB(payload, w, h) || w <= 0 || h <= 0 || w > 1024 || h > 1024 {
		return nil, false
	}
	hdrSize := int(binary.LittleEndian.Uint32(payload[0:4]))
	pixels := payload[hdrSize:]
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		// DIB rows are stored bottom-up.
		srcRow := (h - 1 - y) * w * 4
		dstRow := y * img.Stride
		for x := range w {
			s := srcRow + x*4
			d := dstRow + x*4
			img.Pix[d+0] = pixels[s+2] // R
			img.Pix[d+1] = pixels[s+1] // G
			img.Pix[d+2] = pixels[s+0] // B
			img.Pix[d+3] = pixels[s+3] // A
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func appBundlePath(pkg inventory.SystemPackage) string {
	for _, art := range pkg.Artifacts {
		if strings.HasSuffix(strings.ToLower(art), ".app") {
			return art
		}
	}
	if strings.HasSuffix(strings.ToLower(pkg.Path), ".app") {
		return pkg.Path
	}
	return ""
}
