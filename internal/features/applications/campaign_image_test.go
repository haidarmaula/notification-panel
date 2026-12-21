package applications

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestCampaignImageValidation(t *testing.T) {
	makeImage := func(width int) string {
		t.Helper()
		var out bytes.Buffer
		if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, width, 2))); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(out.Bytes())
	}

	paddedImage := func(size int) string {
		t.Helper()
		data, err := base64.StdEncoding.DecodeString(makeImage(10))
		if err != nil {
			t.Fatal(err)
		}
		chunk := make([]byte, size-len(data))
		binary.BigEndian.PutUint32(chunk, uint32(len(chunk)-12))
		copy(chunk[4:], "npAD")
		binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
		end := len(data) - 12 // Insert the ancillary chunk just before IEND.
		padded := append(bytes.Clone(data[:end]), chunk...)
		return base64.StdEncoding.EncodeToString(append(padded, data[end:]...))
	}

	for _, test := range []struct {
		name  string
		input string
		ok    bool
	}{
		{"clear", "", true},
		{"png", makeImage(10), true},
		{"exactly 1 MiB", paddedImage(1 << 20), true},
		{"one byte over 1 MiB", paddedImage(1<<20 + 1), false},
		{"dimensions", makeImage(1601), false},
		{"non image", base64.StdEncoding.EncodeToString([]byte("text")), false},
		{"file size", strings.Repeat("A", base64.StdEncoding.EncodedLen(campaignImageLimit)+4), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseCampaignImage(test.input)
			if (err == nil) != test.ok || (test.input != "" && test.ok && len(got) == 0) {
				t.Fatalf("decoded %d bytes with error %v", len(got), err)
			}
		})
	}
}
