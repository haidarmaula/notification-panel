package applications

import (
	"bytes"
	"encoding/base64"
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

	for _, test := range []struct {
		name  string
		input string
		ok    bool
	}{
		{"clear", "", true},
		{"png", makeImage(10), true},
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
