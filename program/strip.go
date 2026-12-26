package main

// The strip: a magenta frame, inside it 32 x 12 black and white cells = 48 bytes. The layout of the bytes is described
// in docs/PROTOCOL.md and at the top of the game module Client.Telemetry.

import (
	"encoding/binary"
	"errors"
	"image"
	"math"
)

const (
	cols, rows = 32, 12
	stripBytes = cols * rows / 8
	outerCols  = cols + 2
	outerRows  = rows + 2
	version    = 1
)

// Frame is a BGRA picture.
type Frame struct {
	W, H, Stride int
	Pix          []byte
}

func (f *Frame) at(x, y int) (r, g, b int) {
	i := y*f.Stride + x*4
	return int(f.Pix[i+2]), int(f.Pix[i+1]), int(f.Pix[i])
}

func (f *Frame) magenta(x, y int) bool {
	if x < 0 || y < 0 || x >= f.W || y >= f.H {
		return false
	}
	r, g, b := f.at(x, y)
	return r > 150 && b > 150 && r-g > 90 && b-g > 90
}

func crc16(b []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, v := range b {
		crc ^= uint16(v) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

var (
	errNoStrip = errors.New("полоска не найдена")
	errBadCRC  = errors.New("полоска видна, но контрольная сумма не сошлась")
	errVersion = errors.New("полоска другой версии: обновите программу")
)

// readAt reads the cells of the strip whose outer border is rect.
func readAt(f *Frame, rect image.Rectangle) ([]byte, error) {
	if rect.Min.X < 0 || rect.Min.Y < 0 || rect.Max.X > f.W || rect.Max.Y > f.H {
		return nil, errNoStrip
	}
	cw := float64(rect.Dx()) / outerCols
	ch := float64(rect.Dy()) / outerRows
	px := func(c int) int { return rect.Min.X + int((float64(c)+0.5)*cw) }
	py := func(r int) int { return rect.Min.Y + int((float64(r)+0.5)*ch) }
	for c := 0; c < outerCols; c++ {
		if !f.magenta(px(c), py(0)) || !f.magenta(px(c), py(outerRows-1)) {
			return nil, errNoStrip
		}
	}
	for r := 0; r < outerRows; r++ {
		if !f.magenta(px(0), py(r)) || !f.magenta(px(outerCols-1), py(r)) {
			return nil, errNoStrip
		}
	}
	out := make([]byte, stripBytes)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			R, G, B := f.at(px(c+1), py(r+1))
			if R+G+B > 384 {
				n := r*cols + c
				out[n/8] |= 0x80 >> (n % 8)
			}
		}
	}
	if crc16(out[:stripBytes-2]) != binary.LittleEndian.Uint16(out[stripBytes-2:]) || out[0] != 'M' {
		return nil, errBadCRC
	}
	if out[1] != version {
		return nil, errVersion
	}
	return out, nil
}

// findStrip looks for the magenta frame in the whole picture. The best error of the candidates comes back when none reads.
func findStrip(f *Frame) (image.Rectangle, []byte, error) {
	best := error(errNoStrip)
	const minW = outerCols * 5 / 2
	for y := 0; y < f.H; y++ {
		x := 0
		for x < f.W {
			// a run of minW must cover a multiple of minW-1: most pixels are never looked at
			if !f.magenta(x, y) {
				x += minW - 1
				continue
			}
			x0, x1 := x, x
			for f.magenta(x0-1, y) {
				x0--
			}
			for f.magenta(x1+1, y) {
				x1++
			}
			x = x1 + 1 + (minW - 1)
			w := x1 - x0 + 1
			if w < minW || f.magenta(x0+w/2, y-1) && f.magenta(x0+1, y-1) && f.magenta(x1-1, y-1) {
				continue // too short, or not the first line of the border
			}
			cell := float64(w) / outerCols
			yy := y
			for f.magenta(x0+int(cell/2), yy+1) {
				yy++
			}
			h := yy - y + 1
			if math.Abs(float64(h)-cell*outerRows) > cell/2+2 {
				continue
			}
			// a pixel of the game beside the border may be magenta by chance: every edge must be so at three places
			row := func(y int) bool { return f.magenta(x0+w/4, y) && f.magenta(x0+w/2, y) && f.magenta(x0+w*3/4, y) }
			col := func(x int) bool { return f.magenta(x, y+h/4) && f.magenta(x, y+h/2) && f.magenta(x, y+h*3/4) }
			l, r := x0, x1
			for n := 0; n < 3 && !row(yy); n++ {
				yy--
			}
			for n := 0; n < 3 && !col(l); n++ {
				l++
			}
			for n := 0; n < 3 && !col(r); n++ {
				r--
			}
			rect := image.Rect(l, y, r+1, yy+1)
			data, err := readAt(f, rect)
			if err == nil {
				return rect, data, nil
			}
			if err != errNoStrip {
				best = err
			}
		}
	}
	return image.Rectangle{}, nil, best
}

// drawStrip paints the strip: for the demo source and the tests.
func drawStrip(f *Frame, data []byte, x, y, w, h float64) {
	for py := int(y); py < f.H && float64(py) < y+h; py++ {
		for px := int(x); px < f.W && float64(px) < x+w; px++ {
			c := int((float64(px) + 0.5 - x) / w * outerCols)
			r := int((float64(py) + 0.5 - y) / h * outerRows)
			if px < 0 || py < 0 || float64(px)+0.5 < x || float64(py)+0.5 < y || c >= outerCols || r >= outerRows {
				continue
			}
			R, G, B := byte(255), byte(0), byte(255)
			if c > 0 && r > 0 && c <= cols && r <= rows {
				n := (r-1)*cols + c - 1
				v := byte(0)
				if data[n/8]&(0x80>>(n%8)) != 0 {
					v = 255
				}
				R, G, B = v, v, v
			}
			i := py*f.Stride + px*4
			f.Pix[i], f.Pix[i+1], f.Pix[i+2], f.Pix[i+3] = B, G, R, 255
		}
	}
}

func newFrame(w, h int) *Frame { return &Frame{w, h, w * 4, make([]byte, w*h*4)} }
