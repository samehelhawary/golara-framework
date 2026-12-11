package image

import (
	"encoding/binary"
	"testing"
)

func TestExifOrientation(t *testing.T) {
	plain := quadrantJPEG(t, 8, 8, 0, nil)
	for o := 1; o <= 8; o++ {
		for _, bo := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
			if got := exifOrientation(withExif(plain, o, bo)); got != o {
				t.Errorf("orientation %d (%v) = %d", o, bo, got)
			}
		}
	}
	if exifOrientation(plain) != 1 {
		t.Error("no exif")
	}
	bad := [][]byte{
		nil,
		[]byte("not a jpeg"),
		{0xFF, 0xD8, 0x00, 0x00},             // no marker
		{0xFF, 0xD8, 0xFF, 0xFF, 0xD9, 0x00}, // fill byte then EOI
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x01}, // bad length
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x40}, // segment past the end
		withExif(plain, 9, binary.BigEndian), // out of range
	}
	for i, b := range bad {
		if got := exifOrientation(b); got != 1 {
			t.Errorf("bad %d = %d", i, got)
		}
	}
	tiffs := [][]byte{
		[]byte("II"),
		[]byte("XX*\x00\x08\x00\x00\x00"),
		[]byte("II\x2b\x00\x08\x00\x00\x00"),      // wrong magic
		[]byte("II*\x00\x04\x00\x00\x00"),         // IFD inside the header
		[]byte("II*\x00\x08\x00\x00\x00\x02\x00"), // entries past the end
		// Orientation with a LONG type.
		[]byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x04\x00\x01\x00\x00\x00\x06\x00\x00\x00"),
	}
	for i, b := range tiffs {
		if got := tiffOrientation(b); got != 1 {
			t.Errorf("tiff %d = %d", i, got)
		}
	}
}
