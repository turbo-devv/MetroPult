package main

// Lines between the program and the board, the same over USB and UDP. See docs/PROTOCOL.md.
//   to the board:   $P,<seq>,<g0>..<g7>,<lamps hex8>,<number>*<xor>     gauges 0-1000, number 32767 = dark
//                   $Q*<xor>                                            who are you
//   from the board: $H,1,<name>*<xor>     $S,<contacts, hex>*<xor>   on every change and 4 times a second

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	nGauges = 8
	nLamps  = 32
	blank   = 32767
)

func seal(body string) string {
	x := byte(0)
	for i := 0; i < len(body); i++ {
		x ^= body[i]
	}
	return fmt.Sprintf("$%s*%02X\n", body, x)
}

func unseal(line string) (string, bool) {
	line = strings.TrimSpace(line)
	i := strings.LastIndexByte(line, '*')
	if len(line) < 4 || line[0] != '$' || i < 1 || len(line)-i != 3 {
		return "", false
	}
	want, err := strconv.ParseUint(line[i+1:], 16, 8)
	x := byte(0)
	for _, c := range []byte(line[1:i]) {
		x ^= c
	}
	return line[1:i], err == nil && byte(want) == x
}

// Outputs is what the board shows.
type Outputs struct {
	Gauges [nGauges]int `json:"gauges"`
	Lamps  uint32       `json:"lamps"`
	Digits int          `json:"digits"`
}

func (o Outputs) line(seq byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "P,%d", seq)
	for _, g := range o.Gauges {
		fmt.Fprintf(&b, ",%d", g)
	}
	fmt.Fprintf(&b, ",%08X,%d", o.Lamps, o.Digits)
	return seal(b.String())
}

// Gauge maps Src from Min..Max to Lo..Hi of the scale 0-1000 (Lo > Hi turns the needle round).
type Gauge struct {
	Src string  `json:"src"`
	Min float64 `json:"min"`
	Max float64 `json:"max"`
	Lo  int     `json:"lo"`
	Hi  int     `json:"hi"`
}

func mapOutputs(p *Profile, s *State) Outputs {
	o := Outputs{Digits: blank}
	val := func(src string) float64 {
		if s == nil {
			return 0
		}
		return s.V[src]
	}
	for i, g := range p.Gauges {
		if i >= nGauges || g.Src == "" {
			continue
		}
		k := 0.0
		if s != nil && g.Max != g.Min {
			k = math.Max(0, math.Min(1, (val(g.Src)-g.Min)/(g.Max-g.Min)))
		} else if g.Min < 0 && g.Max > 0 { // no data: a two-sided needle rests at zero
			k = -g.Min / (g.Max - g.Min)
		}
		v := math.Round(float64(g.Lo) + k*float64(g.Hi-g.Lo))
		o.Gauges[i] = int(math.Max(0, math.Min(1000, v)))
	}
	for i, src := range p.Lamps {
		if i < nLamps && src != "" && val(src) != 0 {
			o.Lamps |= 1 << i
		}
	}
	if p.Digits != "" && s != nil && s.InCab {
		o.Digits = int(math.Round(val(p.Digits)))
	}
	return o
}

// parseBoard reads one line of the board.
func parseBoard(line string) (kind string, args []string, ok bool) {
	body, ok := unseal(line)
	if !ok {
		return "", nil, false
	}
	f := strings.Split(body, ",")
	switch f[0] {
	case "H":
		ok = len(f) >= 3
	case "S":
		ok = len(f) == 2
		if ok {
			_, err := strconv.ParseUint(f[1], 16, 64)
			ok = err == nil
		}
	default:
		ok = false
	}
	return f[0], f[1:], ok
}
