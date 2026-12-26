package main

import (
	"image"
	"time"
)

// demoCapture draws the strip itself: the whole way through the reader, without the game.
type demoCapture struct {
	begin time.Time
	next  time.Time
	n     byte
}

func (d *demoCapture) Grab(r image.Rectangle) (*Frame, error) {
	if time.Now().Before(d.next) {
		return nil, nil
	}
	d.next = time.Now().Add(100 * time.Millisecond)
	d.n++
	f := newFrame(400, 200)
	drawStrip(f, demoData(time.Since(d.begin), d.n), 200, 100, outerCols*4, outerRows*4)
	if r.Empty() {
		return f, nil
	}
	return &Frame{r.Dx(), r.Dy(), f.Stride, f.Pix[r.Min.Y*f.Stride+r.Min.X*4:]}, nil
}

func (d *demoCapture) Close() {}

// the session "demo" is for the tests and -read
func openCapture(session string) (Capture, error) {
	if session == "demo" {
		return &demoCapture{begin: time.Now()}, nil
	}
	return openWindow(session)
}
