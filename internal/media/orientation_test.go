package media

import (
	"encoding/binary"
	"testing"
)

// exifIFD builds a TIFF IFD0 holding a single orientation tag entry.
func exifIFD(t *testing.T, order binary.ByteOrder, value uint16) []byte {
	t.Helper()
	u16 := func(v uint32) []byte {
		b := make([]byte, 2)
		if order == binary.LittleEndian {
			binary.LittleEndian.PutUint16(b, uint16(v))
		} else {
			binary.BigEndian.PutUint16(b, uint16(v))
		}
		return b
	}
	u32 := func(v uint32) []byte {
		b := make([]byte, 4)
		if order == binary.LittleEndian {
			binary.LittleEndian.PutUint32(b, v)
		} else {
			binary.BigEndian.PutUint32(b, v)
		}
		return b
	}
	head := []byte("II")
	if order == binary.BigEndian {
		head = []byte("MM")
	}
	tiff := append(head, u16(42)...)
	tiff = append(tiff, u32(8)...)      // IFD0 starts right after the header
	tiff = append(tiff, u16(1)...)      // one entry
	tiff = append(tiff, u16(0x0112)...) // orientation tag
	tiff = append(tiff, u16(3)...)      // SHORT
	tiff = append(tiff, u32(1)...)      // count
	tiff = append(tiff, u16(uint32(value))...)
	return append(tiff, 0, 0) // pad the entry to 12 bytes
}

// exifSegment wraps an IFD in the APP1 payload header.
func exifSegment(t *testing.T, order binary.ByteOrder, value uint16) []byte {
	t.Helper()
	seg := []byte("Exif\x00\x00")
	return append(seg, exifIFD(t, order, value)...)
}

// jpegFrame wraps an APP1 EXIF segment in a minimal JPEG marker frame.
func jpegFrame(t *testing.T, app1 []byte) []byte {
	t.Helper()
	out := []byte{0xff, 0xd8}
	if len(app1) > 0 {
		size := len(app1) + 2
		out = append(out, 0xff, 0xe1, byte(size>>8), byte(size))
		out = append(out, app1...)
	}
	return append(out, 0xff, 0xda, 0x00, 0x00)
}

func TestJPEGOrientationReadsExif(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order binary.ByteOrder
		value uint16
		want  Orientation
	}{
		{"little endian", binary.LittleEndian, 6, 6},
		{"big endian", binary.BigEndian, 3, 3},
		{"identity", binary.LittleEndian, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jpg := jpegFrame(t, exifSegment(t, tc.order, tc.value))
			if got := JPEGOrientation(jpg); got != tc.want {
				t.Fatalf("orientation = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestJPEGOrientationWithoutExif(t *testing.T) {
	jpg := jpegFrame(t, nil)
	if got := JPEGOrientation(jpg); got != 1 {
		t.Fatalf("plain JPEG orientation = %d, want 1", got)
	}
	notJPEG := []byte("not a jpeg at all")
	if got := JPEGOrientation(notJPEG); got != 1 {
		t.Fatalf("non-JPEG orientation = %d, want 1", got)
	}
}

func TestJPEGOrientationRejectsBrokenSegments(t *testing.T) {
	for _, tc := range []struct {
		name string
		jpg  []byte
	}{
		{
			// Segment length runs past the end of the data.
			"oversized segment",
			[]byte{0xff, 0xd8, 0xff, 0xe1, 0x7f, 0xff, 0x00},
		},
		{
			// Truncated segment length field.
			"short length",
			[]byte{0xff, 0xd8, 0xff, 0xe1, 0x02},
		},
		{
			// APP1 whose payload is not an EXIF header.
			"foreign app1",
			jpegFrame(t, []byte("XMP\x00data\x00\x00")),
		},
		{
			// Orientation value outside 1-8 is ignored and the scan continues.
			"out of range value",
			jpegFrame(t, exifSegment(t, binary.LittleEndian, 9)),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := JPEGOrientation(tc.jpg); got != 1 {
				t.Fatalf("orientation = %d, want 1", got)
			}
		})
	}
}

func TestJPEGOrientationSkipsFillBytes(t *testing.T) {
	body := exifSegment(t, binary.LittleEndian, 8)
	out := []byte{0xff, 0xd8}
	for range 3 { // fill bytes between SOI and the APP1 marker
		out = append(out, 0xff)
	}
	size := len(body) + 2
	out = append(out, 0xe1, byte(size>>8), byte(size))
	out = append(out, body...)
	out = append(out, 0xff, 0xda)
	if got := JPEGOrientation(out); got != 8 {
		t.Fatalf("fill-byte prefixed JPEG orientation = %d, want 8", got)
	}
}

func TestOrientationSize(t *testing.T) {
	for _, o := range []Orientation{0, 1, 2, 3, 4} {
		w, h := o.Size(100, 50)
		if w != 100 || h != 50 {
			t.Fatalf("orientation %d size = %dx%d, want 100x50", o, w, h)
		}
	}
	for _, o := range []Orientation{5, 6, 7, 8} {
		w, h := o.Size(100, 50)
		if w != 50 || h != 100 {
			t.Fatalf("orientation %d size = %dx%d, want 50x100", o, w, h)
		}
	}
}
