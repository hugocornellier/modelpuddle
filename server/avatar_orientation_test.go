package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func exifJPEG(t *testing.T, picture image.Image, orientation int, order binary.ByteOrder) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, picture, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	tiff := make([]byte, 26)
	if order == binary.LittleEndian {
		copy(tiff[:2], "II")
	} else {
		copy(tiff[:2], "MM")
	}
	order.PutUint16(tiff[2:4], 42)
	order.PutUint32(tiff[4:8], 8)
	order.PutUint16(tiff[8:10], 1)
	order.PutUint16(tiff[10:12], 0x0112)
	order.PutUint16(tiff[12:14], 3)
	order.PutUint32(tiff[14:18], 1)
	order.PutUint16(tiff[18:20], uint16(orientation))
	segment := append([]byte("Exif\x00\x00"), tiff...)
	result := append([]byte{}, encoded.Bytes()[:2]...)
	result = append(result, 0xff, 0xe1, byte((len(segment)+2)>>8), byte(len(segment)+2))
	result = append(result, segment...)
	return append(result, encoded.Bytes()[2:]...)
}

func TestJPEGExifOrientations(t *testing.T) {
	base := image.NewNRGBA(image.Rect(0, 0, 96, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 96; x++ {
			// Distinct, block-aligned values make this image asymmetric in both axes.
			value := uint8(20 + ((x/16)*31+(y/16)*43)%210)
			base.SetNRGBA(x, y, color.NRGBA{R: value, G: value, B: value, A: 255})
		}
	}
	baseline, err := processAvatar(exifJPEG(t, base, 1, binary.LittleEndian))
	if err != nil {
		t.Fatal(err)
	}
	inverse := []int{0, 1, 2, 3, 4, 5, 8, 7, 6}
	for orientation := 1; orientation <= 8; orientation++ {
		t.Run(fmt.Sprint(orientation), func(t *testing.T) {
			var order binary.ByteOrder = binary.LittleEndian
			if orientation%2 == 0 {
				order = binary.BigEndian
			}
			input := exifJPEG(t, orientAvatar(base, inverse[orientation]), orientation, order)
			if got := jpegOrientation(input); got != orientation {
				t.Fatalf("orientation: got %d", got)
			}
			output, err := processAvatar(input)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(output, baseline) {
				t.Fatal("oriented photo does not match orientation 1")
			}
		})
	}
	broken := exifJPEG(t, base, 6, binary.LittleEndian)
	broken[14] = 'X' // Invalid TIFF byte order inside an otherwise valid APP1 segment.
	if jpegOrientation(broken) != 1 {
		t.Fatal("malformed Exif was not ignored")
	}
	if _, err := processAvatar(broken); err != nil {
		t.Fatal("malformed Exif blocked upload:", err)
	}
}
