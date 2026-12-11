package main

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
)

// imageInfo is what an image file says of itself before its pixels.
type imageInfo struct {
	// Format is the kind of file: png, jpeg, gif or webp.
	Format string

	// Width and Height are in pixels.
	Width  int
	Height int
}

// readImageInfo reads what the image in a file is, from the head of the
// file alone, and reports whether it is an image of a kind that is
// known.
func readImageInfo(path string) (info imageInfo, ok bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return info, false, err
	}
	defer f.Close()

	config, format, err := image.DecodeConfig(f)
	if err == nil {
		info = imageInfo{
			Format: format,
			Width:  config.Width,
			Height: config.Height,
		}
		return info, true, nil
	}
	// The standard library has no WebP, whose head says as much.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return info, false, err
	}
	head := make([]byte, webpHead)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return info, false, err
	}
	info, ok = webpInfo(head[:n])
	return info, ok, nil
}

// webpHead is how much of a WebP file says its size, whichever of the
// three kinds it is.
const webpHead = 30

// webpInfo returns what the head of a WebP file says the image is, and
// reports whether it is one. The file is a RIFF container whose first
// chunk is the image, lossy (VP8) or lossless (VP8L), or where the file
// has more than an image, as transparency, its canvas (VP8X).
func webpInfo(head []byte) (info imageInfo, ok bool) {
	if len(head) < webpHead {
		return info, false
	}
	if string(head[0:4]) != "RIFF" || string(head[8:12]) != "WEBP" {
		return info, false
	}
	// A chunk's data is after its name and its size, at 20.
	data := head[20:]
	switch string(head[12:16]) {
	case "VP8 ":
		// A frame tag of three bytes, a start code of three, and the
		// two sizes in fourteen bits each.
		if data[3] != 0x9d || data[4] != 0x01 || data[5] != 0x2a {
			return info, false
		}
		info.Width = (int(data[6]) | int(data[7])<<8) & 0x3fff
		info.Height = (int(data[8]) | int(data[9])<<8) & 0x3fff

	case "VP8L":
		// A signature, and the two sizes less one in fourteen bits
		// each, one after the other.
		if data[0] != 0x2f {
			return info, false
		}
		bits := int(data[1]) | int(data[2])<<8 | int(data[3])<<16 | int(data[4])<<24
		info.Width = bits&0x3fff + 1
		info.Height = bits>>14&0x3fff + 1

	case "VP8X":
		// Flags in four bytes, and the two sizes less one in three
		// bytes each.
		info.Width = (int(data[4]) | int(data[5])<<8 | int(data[6])<<16) + 1
		info.Height = (int(data[7]) | int(data[8])<<8 | int(data[9])<<16) + 1

	default:
		return info, false
	}
	info.Format = "webp"
	return info, true
}
