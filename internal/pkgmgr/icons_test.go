package pkgmgr

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func makeTestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractICNSPNG(t *testing.T) {
	small := makeTestPNG(t, 16, 16, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	ideal := makeTestPNG(t, 64, 64, color.NRGBA{R: 200, G: 100, B: 50, A: 255})

	var buf bytes.Buffer
	buf.WriteString("icns")
	total := 8 + (8 + len(small)) + (8 + len(ideal))
	_ = binary.Write(&buf, binary.BigEndian, uint32(total))

	buf.WriteString("icp4")
	_ = binary.Write(&buf, binary.BigEndian, uint32(8+len(small)))
	buf.Write(small)

	buf.WriteString("ic12")
	_ = binary.Write(&buf, binary.BigEndian, uint32(8+len(ideal)))
	buf.Write(ideal)

	got, ok := extractICNSPNG(buf.Bytes())
	if !ok {
		t.Fatal("extractICNSPNG returned ok=false")
	}
	if !bytes.Equal(got, ideal) {
		t.Fatalf("extractICNSPNG chose wrong chunk: len=%d want=%d", len(got), len(ideal))
	}

	if _, ok := extractICNSPNG([]byte("not-icns")); ok {
		t.Fatal("expected invalid icns to fail")
	}
}

func TestExtractICOPNG(t *testing.T) {
	t.Run("embedded PNG frame", func(t *testing.T) {
		frame := makeTestPNG(t, 64, 64, color.NRGBA{R: 229, G: 88, B: 43, A: 255})
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // icon type
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // count
		buf.Write([]byte{64, 64, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(frame)))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(6+16))
		buf.Write(frame)

		got, ok := extractICOPNG(buf.Bytes())
		if !ok {
			t.Fatal("extractICOPNG returned ok=false")
		}
		if !bytes.Equal(got, frame) {
			t.Fatalf("got len %d, want %d", len(got), len(frame))
		}
	})

	t.Run("32-bit BGRA DIB frame", func(t *testing.T) {
		const w, h = 2, 2
		var dib bytes.Buffer
		_ = binary.Write(&dib, binary.LittleEndian, uint32(40)) // BITMAPINFOHEADER
		_ = binary.Write(&dib, binary.LittleEndian, int32(w))   // width
		_ = binary.Write(&dib, binary.LittleEndian, int32(h*2)) // height (XOR + AND)
		_ = binary.Write(&dib, binary.LittleEndian, uint16(1))  // planes
		_ = binary.Write(&dib, binary.LittleEndian, uint16(32)) // bpp
		_ = binary.Write(&dib, binary.LittleEndian, uint32(0))  // BI_RGB
		_ = binary.Write(&dib, binary.LittleEndian, uint32(16)) // image size
		_ = binary.Write(&dib, binary.LittleEndian, make([]byte, 16))
		// Bottom row (y=1): blue, green. Top row (y=0): red, white.
		dib.Write([]byte{
			255, 0, 0, 255, 0, 255, 0, 255,
			0, 0, 255, 255, 255, 255, 255, 255,
		})

		var ico bytes.Buffer
		_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		ico.Write([]byte{w, h, 0, 0})
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(dib.Len()))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(6+16))
		ico.Write(dib.Bytes())

		got, ok := extractICOPNG(ico.Bytes())
		if !ok {
			t.Fatal("extractICOPNG DIB returned ok=false")
		}
		img, err := png.Decode(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("decode png: %v", err)
		}
		r, g, b, a := img.At(0, 0).RGBA()
		if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 || a>>8 != 255 {
			t.Fatalf("top-left pixel = (%d,%d,%d,%d), want red", r>>8, g>>8, b>>8, a>>8)
		}
	})
}
