package browser

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"miniskydive-go/agent"
)

func TestThumbnailAndCoordinates(t *testing.T) {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1600, 900)), nil); err != nil {
		t.Fatal(err)
	}
	data, w, h, e := thumbnail(b.Bytes())
	if e != nil || w != 1280 || h != 720 || len(data) == 0 {
		t.Fatal(w, h, e)
	}
	x, y := cssPoint(agent.Point{X: 640, Y: 360}, agent.Frame{Width: 800, Height: 450}, agent.Frame{Width: w, Height: h})
	if x != 400 || y != 225 {
		t.Fatal(x, y)
	}
	if _, _, _, err := thumbnail([]byte("bad")); err == nil {
		t.Fatal("invalid image")
	}
}
