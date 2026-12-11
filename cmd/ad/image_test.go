package main

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestWebpInfo holds what the head of a WebP file says of its image, of
// each of the three kinds the container's specification has.
func TestWebpInfo(t *testing.T) {
	for _, test := range []struct {
		name string
		head string

		exp   imageInfo
		expOK bool
	}{
		{
			name: "lossy",
			head: webpLossy,
			exp: imageInfo{
				Format: "webp",
				Width:  640,
				Height: 480,
			},
			expOK: true,
		},
		{
			name: "lossless",
			head: webpLossless,
			exp: imageInfo{
				Format: "webp",
				Width:  640,
				Height: 480,
			},
			expOK: true,
		},
		{
			name: "with transparency",
			head: webpAlpha,
			exp: imageInfo{
				Format: "webp",
				Width:  300,
				Height: 200,
			},
			expOK: true,
		},
		{
			name: "cut short",
			head: webpLossy[:20],
		},
		{
			name: "another file",
			head: pngImage[:webpHead],
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			act, ok := webpInfo([]byte(test.head))
			if ok != test.expOK {
				t.Errorf("ok: %t; want %t", ok, test.expOK)
			}
			if !cmp.Equal(test.exp, act) {
				t.Errorf(
					"info: %s",
					cmp.Diff(test.exp, act),
				)
			}
		})
	}
}

// pngImage is a PNG file, grey, of 3 by 2 pixels and 78 bytes.
const pngImage = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x03\x00\x00\x00\x02\b\x00\x00\x00\x00\xb8\x1f9\xc6" +
	"\x00\x00\x00\x15IDATx\x9c\x00\b\x00\xf7\xff\x02\x00\x00\x00\x02\x00\x00\x00\x03\x00\x00 \x00\x05>okY" +
	"\x00\x00\x00\x00IEND\xaeB`\x82"

// The first 30 bytes of three WebP files, as cwebp 1.x wrote them: one
// of 640 by 480 pixels, lossy and lossless, and one of 300 by 200 with
// transparency.
const (
	webpLossy = "RIFF\xa8\x02\x00\x00WEBPVP8 \x9c\x02\x00\x00" +
		"\x90\x44\x00\x9d\x01\x2a\x80\x02\xe0\x01"
	webpLossless = "RIFF\x2e\x00\x00\x00WEBPVP8L\x22\x00\x00\x00" +
		"\x2f\x7f\xc2\x77\x00\x07\x10\xfd\x8f\xfe"
	webpAlpha = "RIFF\x04\x01\x00\x00WEBPVP8X\x0a\x00\x00\x00" +
		"\x10\x00\x00\x00\x2b\x01\x00\xc7\x00\x00"
)
