package imagemeta

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"reflect"
	"slices"
	"testing"
)

// secret stands for everything a picture must not give away.
const secret = "52.3702N 4.8952E"

func picture() *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, 32, 16), color.Palette{color.White, color.Black, color.RGBA{R: 200, A: 255}})
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 3)
	}
	return img
}

// exif is Exif data as a phone writes it: the orientation among other entries, and
// the position behind them.
func exif(order binary.AppendByteOrder, o uint16) []byte {
	magic := "MM\x00*"
	if order == binary.LittleEndian {
		magic = "II*\x00"
	}
	out := order.AppendUint32([]byte(magic), 8)
	entries := [][2]uint32{{0x010f, 5}, {0x8825, 60}}
	n := uint16(len(entries))
	if o != 0 {
		n++
	}
	out = order.AppendUint16(out, n)
	if o != 0 {
		out = order.AppendUint16(out, 0x0112)
		out = order.AppendUint16(out, 3)
		out = order.AppendUint32(out, 1)
		out = order.AppendUint16(out, o)
		out = append(out, 0, 0)
	}
	for _, e := range entries {
		out = order.AppendUint16(out, uint16(e[0]))
		out = order.AppendUint16(out, 4)
		out = order.AppendUint32(out, 1)
		out = order.AppendUint32(out, e[1])
	}
	return append(order.AppendUint32(out, 0), secret...)
}

func segment(marker byte, payload string) []byte {
	out := binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(payload)+2))
	return append(out, payload...)
}

func encodeJPEG(t testing.TB) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, picture(), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// photo is a JPEG with all that phones and editors put into it.
func photo(t testing.TB, exifData []byte) []byte {
	plain := encodeJPEG(t)
	return slices.Concat(plain[:2],
		segment(0xe0, "JFIF\x00\x01\x01\x00\x00\x48\x00\x48\x00\x00"),
		segment(0xe0, "JFXX\x00\x10"+secret),
		segment(0xe1, "Exif\x00\x00"+string(exifData)),
		segment(0xe1, "http://ns.adobe.com/xap/1.0/\x00<x>"+secret+"</x>"),
		segment(0xe2, "ICC_PROFILE\x00\x01\x01profile"),
		segment(0xe2, "MPF\x00"+secret),
		segment(0xed, "Photoshop 3.0\x00"+secret),
		[]byte(secret), // between two segments
		segment(0xfe, secret),
		plain[2:],
		// The second picture of a phone, with its own metadata.
		segment(0xd8, ""), segment(0xe1, "Exif\x00\x00"+string(exifData)),
	)
}

func clean(t *testing.T, in []byte) []byte {
	t.Helper()
	before := bytes.Clone(in)
	if !bytes.Contains(in, []byte(secret)) {
		t.Fatal("the test picture has nothing to remove")
	}
	out := Strip(in)
	if !bytes.Equal(in, before) {
		t.Error("the input was changed")
	}
	if bytes.Contains(out, []byte(secret)) {
		t.Error("the position is still there")
	}
	if again := Strip(out); !bytes.Equal(again, out) {
		t.Error("a second time changes the picture again")
	}
	return out
}

func samePixels(t *testing.T, got, want []byte) {
	t.Helper()
	a, _, err := image.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatalf("the cleaned picture cannot be read: %v", err)
	}
	b, _, err := image.Decode(bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("the pixels are not the same")
	}
}

func TestStripJPEG(t *testing.T) {
	for name, order := range map[string]binary.AppendByteOrder{"big endian": binary.BigEndian, "little endian": binary.LittleEndian} {
		for _, o := range []uint16{0, 1, 6, 9} {
			in := photo(t, exif(order, o))
			out := clean(t, in)
			samePixels(t, out, encodeJPEG(t))
			for _, kept := range []string{"JFIF\x00", "ICC_PROFILE\x00\x01\x01profile"} {
				if !bytes.Contains(out, []byte(kept)) {
					t.Errorf("%s, %d: %q is gone", name, o, kept)
				}
			}
			at := bytes.Index(out, []byte(exifHeader))
			if turned := o >= 2 && o <= 8; turned != (at >= 0) {
				t.Errorf("%s, %d: Exif data at %d", name, o, at)
			} else if turned && orientation(out[at+len(exifHeader):]) != byte(o) {
				t.Errorf("%s: orientation %d is not kept", name, o)
			}
			if !bytes.HasSuffix(out, []byte{0xff, 0xd9}) {
				t.Errorf("%s, %d: something follows the end", name, o)
			}
		}
	}
}

// The colors of a picture coded by Adobe's rules are wrong without its segment.
func TestStripJPEGKeepsAdobe(t *testing.T) {
	plain := encodeJPEG(t)
	adobe := segment(0xee, "Adobe\x00\x64\x00\x00\x00\x00\x01")
	out := clean(t, slices.Concat(plain[:2], adobe, segment(0xee, secret), plain[2:]))
	if !bytes.Contains(out, adobe) {
		t.Error("the segment is gone")
	}
}

func TestStripCutOffJPEG(t *testing.T) {
	in := photo(t, exif(binary.BigEndian, 6))
	end := bytes.LastIndex(in, []byte{0xff, 0xd9})
	out := clean(t, in[:end-5])
	if len(out) < 500 {
		t.Errorf("only %d bytes are left", len(out))
	}
}

func chunk(kind, payload string) []byte { return appendPNGChunk(nil, kind, []byte(payload)) }

func TestStripPNG(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, picture()); err != nil {
		t.Fatal(err)
	}
	plain := b.Bytes()
	const ihdr = 8 + 25
	in := slices.Concat(plain[:ihdr],
		chunk("gAMA", "\x00\x00\xb1\x8f"),
		chunk("eXIf", string(exif(binary.BigEndian, 8))),
		chunk("tEXt", "Comment\x00"+secret),
		chunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+secret),
		chunk("caBX", secret),
		plain[ihdr:], []byte(secret))
	out := clean(t, in)
	samePixels(t, out, plain)
	if !bytes.Contains(out, chunk("gAMA", "\x00\x00\xb1\x8f")) {
		t.Error("the gamma is gone")
	}
	if !bytes.Contains(out, chunk("eXIf", string(orientationOnly(8)))) {
		t.Error("the orientation is gone")
	}
	if !bytes.Contains(out, []byte("PLTE")) || !bytes.HasSuffix(out, chunk("IEND", "")) {
		t.Error("a needed chunk is gone, or something follows the end")
	}

	clean(t, in[:bytes.Index(in, []byte("IDAT"))+10]) // cut off
}

func TestStripGIF(t *testing.T) {
	var b bytes.Buffer
	frames := &gif.GIF{Image: []*image.Paletted{picture(), picture()}, Delay: []int{5, 7}, LoopCount: 3}
	if err := gif.EncodeAll(&b, frames); err != nil {
		t.Fatal(err)
	}
	plain := b.Bytes()
	blocks := func(s string) string { return string(rune(len(s))) + s + "\x00" }
	at := 13 + gifColorTable(plain[10])
	in := slices.Concat(plain[:at],
		[]byte("\x21\xfe"+blocks(secret)),
		[]byte("\x21\xff\x0bXMP DataXMP"+blocks(secret)),
		plain[at:], []byte(secret))
	out := clean(t, in)
	if !bytes.Equal(out, plain) {
		t.Error("more than the metadata is gone")
	}
	got, err := gif.DecodeAll(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Image) != 2 || got.LoopCount != 3 || !slices.Equal(got.Delay, frames.Delay) {
		t.Errorf("the animation is not the same: %d pictures, loop %d, delay %v", len(got.Image), got.LoopCount, got.Delay)
	}
}

func riff(chunks ...[]byte) []byte {
	body := slices.Concat(chunks...)
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(4+len(body)))
	return slices.Concat(out, []byte("WEBP"), body)
}

func TestStripWebP(t *testing.T) {
	c := func(kind, payload string) []byte { return appendWebPChunk(nil, kind, []byte(payload)) }
	const size = "\x00\x00\x00\x1f\x00\x00\x0f\x00\x00"
	in := slices.Concat(riff(
		c("VP8X", "\x3c"+size), // profile, alpha, Exif and XMP
		c("ICCP", "profile"),
		c("ALPH", "alpha"),
		c("VP8 ", "pixels!"),
		c("EXIF", string(exif(binary.LittleEndian, 3))),
		c("XMP ", secret),
		c("ABCD", secret),
	), []byte(secret))
	want := riff(c("VP8X", "\x38"+size), c("ICCP", "profile"), c("ALPH", "alpha"), c("VP8 ", "pixels!"), c("EXIF", string(orientationOnly(3))))
	if out := clean(t, in); !bytes.Equal(out, want) {
		t.Errorf("got  %q\nwant %q", out, want)
	}

	upright := riff(c("VP8X", "\x08"+size), c("VP8L", "pixels"), c("EXIF", "Exif\x00\x00"+string(exif(binary.BigEndian, 1))))
	if out := clean(t, upright); !bytes.Equal(out, riff(c("VP8X", "\x00"+size), c("VP8L", "pixels"))) {
		t.Errorf("got %q", out)
	}
}

func TestStripLeavesTheRestAlone(t *testing.T) {
	for _, in := range []string{
		"", "text", "\xff\xd8\xff", "\x89PNG\r\n\x1a\n", "\x89PNG\r\n\x1a\nsomething else", "GIF89a", "GIF89a not a picture",
		"RIFF\x04\x00\x00\x00WEBP", "RIFF\x04\x00\x00\x00WAVE",
	} {
		if got := Strip([]byte(in)); string(got) != in {
			t.Errorf("%q became %q", in, got)
		}
	}
}

// Nobody checks a picture before it gets here.
func FuzzStrip(f *testing.F) {
	jpg := photo(f, exif(binary.LittleEndian, 6))
	f.Add(jpg)
	f.Add(jpg[:200])
	var b bytes.Buffer
	_ = png.Encode(&b, picture())
	f.Add(b.Bytes())
	b = bytes.Buffer{}
	_ = gif.Encode(&b, picture(), nil)
	f.Add(b.Bytes())
	f.Add(riff(appendWebPChunk(nil, "VP8X", make([]byte, 10)), appendWebPChunk(nil, "VP8 ", []byte("x")), appendWebPChunk(nil, "EXIF", exif(binary.BigEndian, 6))))
	f.Fuzz(func(t *testing.T, in []byte) {
		before := bytes.Clone(in)
		out := Strip(in)
		if !bytes.Equal(in, before) {
			t.Fatal("the input was changed")
		}
		if again := Strip(out); !bytes.Equal(again, out) {
			t.Fatalf("a second time changes the picture again:\n%q\n%q", out, again)
		}
	})
}
