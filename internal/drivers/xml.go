package drivers

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"io"
	"unicode/utf16"
)

// xmlUnmarshal reads pnputil's XML, which may be UTF-16 with a byte order
// mark or UTF-8.
func xmlUnmarshal(raw []byte, v any) error {
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}):
		raw = utf16To8(raw[2:], binary.LittleEndian)
	case bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		raw = utf16To8(raw[2:], binary.BigEndian)
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // already UTF-8
	return d.Decode(v)
}

func utf16To8(b []byte, order binary.ByteOrder) []byte {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = order.Uint16(b[2*i:])
	}
	return []byte(string(utf16.Decode(u)))
}
