// Package imagemeta removes what a picture says about its making: the GPS
// position, the time, the camera, the names and comments that phones and
// editors write into a file. Somebody who sends a photo means to show what is
// on it, not where they live.
//
// Only the metadata goes. The pixels are not encoded again, and what a viewer
// needs to show them right stays: the color profile, the animation, and the
// orientation, without which a photo taken upright would lie on its side.
//
// The lists say what stays, not what goes, so a kind of metadata that nobody
// here has heard of is removed.
package imagemeta

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"strings"
)

// Strip returns the picture without its metadata. It goes by the bytes and not
// by a declared type, which can be wrong. JPEG, PNG, GIF and WebP are read;
// anything else, and what only starts like one of them, comes back as it is. Of a
// file that is cut off, the part that is there is cleaned.
//
// data is never changed. The result can share its memory.
func Strip(data []byte) []byte {
	var out []byte
	var ok bool
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		out, ok = stripJPEG(data)
	case bytes.HasPrefix(data, []byte(pngSignature)):
		out, ok = stripPNG(data)
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		out, ok = stripGIF(data)
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		out, ok = stripWebP(data)
	}
	if !ok {
		return data
	}
	return out
}

// JPEG markers.
const (
	jpegTEM   = 0x01
	jpegRST0  = 0xd0
	jpegRST7  = 0xd7
	jpegSOI   = 0xd8
	jpegEOI   = 0xd9
	jpegSOS   = 0xda
	jpegAPP0  = 0xe0
	jpegAPP1  = 0xe1
	jpegAPP2  = 0xe2
	jpegAPP14 = 0xee
	jpegAPP15 = 0xef
	jpegCOM   = 0xfe
)

const exifHeader = "Exif\x00\x00"

func stripJPEG(data []byte) ([]byte, bool) {
	out := make([]byte, 0, len(data))
	out = append(out, 0xff, jpegSOI)
	oriented, scanned := false, false
	for i := 2; ; {
		// Decoders skip what is between two segments, so it is not an error, but
		// it can hold anything.
		for i < len(data) && data[i] != 0xff {
			i++
		}
		for i < len(data) && data[i] == 0xff {
			i++
		}
		if i >= len(data) {
			// A cut-off file without an end still shows what it has.
			return out, scanned
		}
		marker := data[i]
		i++
		switch {
		case marker == 0x00:
			continue
		case marker == jpegEOI:
			// What follows is not part of this picture: phones put more pictures
			// there, which have metadata of their own.
			return append(out, 0xff, jpegEOI), scanned
		case marker == jpegSOI, marker == jpegTEM, marker >= jpegRST0 && marker <= jpegRST7:
			out = append(out, 0xff, marker)
			continue
		}
		if i+2 > len(data) {
			return out, scanned
		}
		end := i + int(binary.BigEndian.Uint16(data[i:]))
		if end < i+2 || end > len(data) {
			return out, scanned
		}
		payload := data[i+2 : end]
		switch {
		case marker == jpegAPP1 && bytes.HasPrefix(payload, []byte(exifHeader)):
			if o := orientation(payload[len(exifHeader):]); o != 0 && !oriented {
				oriented = true
				exif := append([]byte(exifHeader), orientationOnly(o)...)
				out = append(out, 0xff, jpegAPP1)
				out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
				out = append(out, exif...)
			}
		case keepJPEGSegment(marker, payload):
			out = append(out, 0xff, marker)
			out = append(out, data[i:end]...)
		}
		i = end
		if marker != jpegSOS {
			continue
		}
		scanned = true
		// The compressed pixels run up to the next marker. In them 0xff is
		// followed by a zero, or by a restart marker.
		start := i
		for i < len(data) {
			if data[i] == 0xff && i+1 < len(data) {
				next := data[i+1]
				if next != 0 && next != 0xff && (next < jpegRST0 || next > jpegRST7) {
					break
				}
			}
			i++
		}
		out = append(out, data[start:i]...)
	}
}

func keepJPEGSegment(marker byte, payload []byte) bool {
	switch {
	case marker == jpegAPP0:
		// Not JFXX, which is a small copy of the picture, maybe of the one
		// before it was cropped.
		return bytes.HasPrefix(payload, []byte("JFIF\x00"))
	case marker == jpegAPP2:
		return bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00"))
	case marker == jpegAPP14:
		// How the colors are coded; without it, they are wrong.
		return bytes.HasPrefix(payload, []byte("Adobe"))
	case marker >= jpegAPP0 && marker <= jpegAPP15, marker == jpegCOM:
		return false
	}
	return true
}

const pngSignature = "\x89PNG\r\n\x1a\n"

// pngKept are the chunks that are not needed to read a PNG at all, but to show it
// right. Needed chunks start with a capital letter and always stay.
var pngKept = map[string]bool{
	"tRNS": true, "gAMA": true, "cHRM": true, "sRGB": true, "iCCP": true,
	"cICP": true, "mDCV": true, "cLLI": true, "sBIT": true, "bKGD": true,
	"pHYs": true, "hIST": true, "sPLT": true,
	"acTL": true, "fcTL": true, "fdAT": true, // animation
}

func stripPNG(data []byte) ([]byte, bool) {
	if len(data) < 16 || string(data[12:16]) != "IHDR" {
		return nil, false
	}
	out := make([]byte, 0, len(data))
	out = append(out, pngSignature...)
	for i := len(pngSignature); ; {
		if len(data)-i < 8 {
			return out, true
		}
		size := int64(binary.BigEndian.Uint32(data[i:]))
		kind := string(data[i+4 : i+8])
		if size > int64(len(data)-i-12) {
			if kind == "IDAT" {
				out = append(out, data[i:]...)
			}
			return out, true
		}
		end := i + 12 + int(size)
		switch {
		case kind == "eXIf":
			if o := orientation(data[i+8 : end-4]); o != 0 {
				out = appendPNGChunk(out, kind, orientationOnly(o))
			}
		case kind[0] >= 'A' && kind[0] <= 'Z', pngKept[kind]:
			out = append(out, data[i:end]...)
		}
		i = end
		if kind == "IEND" {
			return out, true
		}
	}
}

func appendPNGChunk(out []byte, kind string, payload []byte) []byte {
	out = binary.BigEndian.AppendUint32(out, uint32(len(payload)))
	start := len(out)
	out = append(out, kind...)
	out = append(out, payload...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
}

// webpKept are the chunks of a WebP file that are the picture, its animation and
// its color profile.
var webpKept = map[string]bool{
	"VP8 ": true, "VP8L": true, "VP8X": true, "ALPH": true,
	"ANIM": true, "ANMF": true, "ICCP": true,
}

// The flags in a VP8X chunk that promise metadata.
const (
	webpXMPFlag  = 0x04
	webpExifFlag = 0x08
)

func stripWebP(data []byte) ([]byte, bool) {
	out := make([]byte, 0, len(data))
	out = append(out, data[:12]...)
	extended, pictured, oriented := -1, false, false
	// The file ends where its header says; anything behind that is not shown.
	limit := min(int64(len(data)), 8+int64(binary.LittleEndian.Uint32(data[4:])))
	for i := int64(12); limit-i >= 8; {
		kind := string(data[i : i+4])
		size := int64(binary.LittleEndian.Uint32(data[i+4:]))
		if size > limit-i-8 {
			if strings.HasPrefix(kind, "VP8") && kind != "VP8X" {
				pictured = true
				out = append(out, data[i:limit]...)
			}
			break
		}
		payload := data[i+8 : i+8+size]
		switch {
		case kind == "EXIF":
			if o := orientation(bytes.TrimPrefix(payload, []byte(exifHeader))); o != 0 && !oriented {
				oriented = true
				out = appendWebPChunk(out, kind, orientationOnly(o))
			}
		case webpKept[kind]:
			if kind == "VP8X" && size > 0 && extended < 0 {
				extended = len(out) + 8
			}
			pictured = pictured || kind != "ICCP" && kind != "VP8X"
			out = appendWebPChunk(out, kind, payload)
		}
		i += 8 + size + size&1
	}
	if !pictured {
		return nil, false
	}
	if extended >= 0 {
		out[extended] &^= webpXMPFlag | webpExifFlag
		if oriented {
			out[extended] |= webpExifFlag
		}
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, true
}

func appendWebPChunk(out []byte, kind string, payload []byte) []byte {
	out = append(out, kind...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(payload)))
	out = append(out, payload...)
	if len(payload)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

// gifKept are the extensions of applications that say how to show a GIF: how often
// it repeats, and its color profile.
var gifKept = map[string]bool{"NETSCAPE2.0": true, "ANIMEXTS1.0": true, "ICCRGBG1012": true}

func stripGIF(data []byte) ([]byte, bool) {
	const header = 13
	if len(data) < header {
		return nil, false
	}
	i := header + gifColorTable(data[10])
	if i > len(data) {
		return nil, false
	}
	out := append(make([]byte, 0, len(data)), data[:i]...)
	for i < len(data) {
		start, keep := i, true
		switch data[i] {
		case 0x3b: // the end
			return append(out, 0x3b), true
		case 0x21: // an extension
			if i+2 > len(data) {
				return out, true
			}
			switch data[i+1] {
			case 0xf9, 0x01: // how to show the next picture, and text drawn on it
			case 0xff:
				keep = i+14 <= len(data) && data[i+2] == 11 && gifKept[string(data[i+3:i+14])]
			default: // comments, and what nobody knows
				keep = false
			}
			i += 2
		case 0x2c: // a picture
			if i+10 > len(data) {
				return out, true
			}
			i += 10 + gifColorTable(data[i+9]) + 1
		default:
			return nil, false
		}
		for {
			if i >= len(data) {
				if data[start] == 0x2c {
					out = append(out, data[start:]...)
				}
				return out, true
			}
			size := int(data[i])
			i += 1 + size
			if size == 0 {
				break
			}
		}
		if keep {
			out = append(out, data[start:min(i, len(data))]...)
		}
	}
	return out, true
}

// gifColorTable returns the size of the color table that the flags announce.
func gifColorTable(flags byte) int {
	if flags&0x80 == 0 {
		return 0
	}
	return 3 << (flags&7 + 1)
}

const (
	tiffOrientation = 0x0112
	tiffShort       = 3
)

// orientation returns how Exif data, without its header, says that the picture has
// to be turned or mirrored: 2 to 8, or 0 when it is to be shown as it is.
func orientation(tiff []byte) byte {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return 0
	}
	at := int64(order.Uint32(tiff[4:]))
	if at+2 > int64(len(tiff)) {
		return 0
	}
	entries := tiff[at+2:]
	for range order.Uint16(tiff[at:]) {
		if len(entries) < 12 {
			return 0
		}
		if order.Uint16(entries) == tiffOrientation {
			if order.Uint16(entries[2:]) != tiffShort {
				return 0
			}
			if o := order.Uint16(entries[8:]); o >= 2 && o <= 8 {
				return byte(o)
			}
			return 0
		}
		entries = entries[12:]
	}
	return 0
}

// orientationOnly is Exif data, without its header, that has nothing but the
// orientation.
func orientationOnly(o byte) []byte {
	return []byte{
		'M', 'M', 0, '*', 0, 0, 0, 8, // big endian, the entries start at 8
		0, 1, // one entry
		tiffOrientation >> 8, tiffOrientation & 0xff, 0, tiffShort, 0, 0, 0, 1, 0, o, 0, 0,
		0, 0, 0, 0, // no more entries
	}
}
