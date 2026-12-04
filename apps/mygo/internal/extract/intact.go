package extract

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif" // the kinds Intact reads the header of
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
)

// Intact reports whether a raster picture came whole: its header reads, and its file runs to its format's end (PNG's
// IEND chunk, its CRC too; JPEG's end-of-image marker, GIF's trailer, WebP's RIFF length). One cut short, in transfer
// or where it is stored, would show broken. The pixels are not decoded: a body may bring 64 pictures of 8 MB. Other
// kinds pass.
func Intact(body []byte, kind string) bool {
	if kind != "image/png" && kind != "image/jpeg" && kind != "image/gif" && kind != "image/webp" {
		return true
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(body)); err != nil {
		return false
	}
	switch kind {
	case "image/png":
		// Chunks after the signature, each its length, type, data and CRC; IEND, the last, is there whole.
		for at := 8; at+8 <= len(body); at += 12 + int(binary.BigEndian.Uint32(body[at:])) {
			if string(body[at+4:at+8]) == "IEND" {
				return at+12+int(binary.BigEndian.Uint32(body[at:])) <= len(body)
			}
		}
		return false
	case "image/jpeg":
		// Markers after the start of image, as a decoder reads them: a segment is passed by its length; a scan's data, or
		// anything between segments, runs to the next 0xFF followed by none of 0 (an 0xFF of the data), 0xFF (fill)
		// and a restart marker.
		for at := 2; at < len(body); {
			next := bytes.IndexByte(body[at:], 0xff)
			if next < 0 || at+next+1 >= len(body) {
				return false
			}
			at += next + 1
			switch m := body[at]; {
			case m == 0xd9:
				return true
			case m == 0 || m == 0xff || m >= 0xd0 && m <= 0xd7:
			case at+3 > len(body):
				return false
			default:
				at += 1 + int(binary.BigEndian.Uint16(body[at+1:]))
			}
		}
		return false
	case "image/gif":
		// Blocks after the screen descriptor and its colour table: an extension's label, or an image's descriptor,
		// colour table and code size, then data sub-blocks up to an empty one; the trailer ends the file.
		at := 13
		if body[10]&0x80 != 0 {
			at += 3 << (body[10]&7 + 1)
		}
		for at < len(body) {
			switch body[at] {
			case 0x3b:
				return true
			case 0x21:
				at += 2
			case 0x2c:
				if at+10 > len(body) {
					return false
				}
				if body[at+9]&0x80 != 0 {
					at += 3 << (body[at+9]&7 + 1)
				}
				at += 11
			default:
				return false
			}
			for at < len(body) && body[at] != 0 {
				at += 1 + int(body[at])
			}
			at++
		}
		return false
	}
	// A WebP's RIFF header gives the length of all that follows it.
	return len(body) >= 8+int(binary.LittleEndian.Uint32(body[4:8]))
}
