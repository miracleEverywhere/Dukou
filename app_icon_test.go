package main

import (
	"bytes"
	"os"
	"testing"

	brand "dukou/resources"
)

func TestAppLogoUsesMakeIconArtwork(t *testing.T) {
	disk, err := os.ReadFile("resources/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(disk, brand.IconPNG) || string(disk[1:4]) != "PNG" {
		t.Fatalf("embedded app logo does not match resources/icon.png")
	}
	if bmp := appLogoBitmap(); bmp == nil {
		t.Fatal("embedded make_icon artwork did not decode to a MyGo bitmap")
	}
}
