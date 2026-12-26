package main

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Frames written by the game module itself (Client.Telemetry Encode, Studio, 2026-12-25).
var fromGame = map[string]string{
	"none": "4D010007000000FFFF000000000000000000000000000000000000000000000000000000000000000000000000005BA8",
	"rk":   "4D0105C8B1013CFFFFFE01031903F5017B00C7FE3703500B112004000B0800000000000000250000000000000000FA8E",
	"ss":   "4D010FFF200346280703FF022003F40100009A01EE024800000000000300060015000600050000000000000000009F85",
}

func gameFrame(t *testing.T, name string) []byte {
	b, err := hex.DecodeString(fromGame[name])
	if err != nil || len(b) != stripBytes {
		t.Fatal(name, err, len(b))
	}
	return b
}

func TestGameFrames(t *testing.T) {
	want := map[string]map[string]float64{
		"none": {"inCab": 0, "speed": 0, "nextLimit": 0},
		"rk": {"inCab": 1, "speed": 43.3, "limit": 60, "kv": -2, "rev": 1, "valve": 3, "nm": 7.93, "tm": 5.01, "tc": 1.23, "current": -313, "hv": 823,
			"battery": 80, "rk": 11, "w18": 37, "L_RP": 1, "L_LSD": 1, "ring": 1, "ARS_60": 1, "ARS_70": 0, "powered": 1, "arsOn": 1, "lk": 1, "mk": 1, "horn": 0},
		"ss": {"speed": 80, "limit": 70, "nextLimit": 40, "arsCode": 7, "kv": 3, "rev": -1, "bvOff": 1, "park": 1, "emerg": 0, "doorsL": 3, "doorsR": 2, "current": 410},
	}
	for name, vals := range want {
		f := newFrame(300, 200)
		drawStrip(f, gameFrame(t, name), 50, 60, outerCols*4, outerRows*4)
		_, d, err := findStrip(f)
		if err != nil {
			t.Fatal(name, err)
		}
		s := parse(d)
		for k, v := range vals {
			if math.Abs(s.V[k]-v) > 1e-9 {
				t.Errorf("%s.%s = %v, want %v", name, k, s.V[k], v)
			}
		}
	}
	if !parse(gameFrame(t, "ss")).Test || parse(gameFrame(t, "none")).InCab {
		t.Error("flags")
	}
}

// Any window, any place, cells from 3 pixels up with a broken size, colours changed by the profile of a display, noise.
func TestFindAnywhere(t *testing.T) {
	const parts, each = 8, 50
	back := make([]byte, 2000*1200*4) // the worst picture behind the strip
	rand.New(rand.NewSource(1)).Read(back)
	var read atomic.Int32
	t.Run("parts", func(t *testing.T) {
		for part := 0; part < parts; part++ {
			t.Run(strconv.Itoa(part), func(t *testing.T) {
				t.Parallel()
				rnd := rand.New(rand.NewSource(int64(part + 2)))
				for i := 0; i < each; i++ {
					W, H := 500+rnd.Intn(1500), 300+rnd.Intn(900)
					f := newFrame(W, H)
					copy(f.Pix, back[rnd.Intn(4096):])
					cell := 3 + rnd.Float64()*min(9, float64(W-4)/outerCols-3, float64(H-4)/outerRows-3)
					w, h := cell*outerCols, cell*outerRows
					x, y := 1+rnd.Float64()*(float64(W)-w-2), 1+rnd.Float64()*(float64(H)-h-2)
					d := demoData(time.Duration(rnd.Intn(40000))*time.Millisecond, byte(i))
					drawStrip(f, d, x, y, w, h)
					at := rnd.Intn(4096)
					for j, v := range f.Pix { // paler colours and noise of +-12
						f.Pix[j] = byte(int(v)*82/100 + 8 + int(back[at+j%65521])*25/256)
					}
					r, got, err := findStrip(f)
					if err != nil || string(got) != string(d) {
						t.Fatalf("%d: window %dx%d cell %.2f at %.1f,%.1f: %v", i, W, H, cell, x, y, err)
					}
					if _, err := readAt(f, r); err != nil {
						t.Fatal("locked reading", err)
					}
					read.Add(1)
				}
			})
		}
	})
	if read.Load() != parts*each {
		t.Error("read", read.Load())
	}
}

func TestDamageIsRefused(t *testing.T) {
	d := gameFrame(t, "rk")
	for bit := 0; bit < stripBytes*8; bit++ {
		c := append([]byte{}, d...)
		c[bit/8] ^= 1 << (bit % 8)
		f := newFrame(200, 100)
		drawStrip(f, c, 10, 10, outerCols*4, outerRows*4)
		if _, _, err := findStrip(f); err == nil {
			t.Fatal("bit", bit, "was let through")
		}
	}
	f := newFrame(640, 480)
	for i := range f.Pix {
		f.Pix[i] = []byte{255, 0, 255, 255}[i%4] // all magenta
	}
	if _, _, err := findStrip(f); err == nil {
		t.Fatal("a magenta screen is no strip")
	}
}

func TestMapping(t *testing.T) {
	p := defaultProfile()
	s := parse(gameFrame(t, "rk"))
	o := mapOutputs(&p, &s)
	if o.Gauges[0] != 433 || o.Gauges[4] != 187 || o.Digits != 43 || o.Lamps&(1<<3) == 0 || o.Lamps&(1<<4) != 0 {
		t.Errorf("%+v", o)
	}
	o = mapOutputs(&p, nil)
	if o.Gauges[0] != 0 || o.Gauges[4] != 500 || o.Lamps != 0 || o.Digits != blank {
		t.Errorf("no data: %+v", o)
	}
	p.Gauges[0].Lo, p.Gauges[0].Hi = 1000, 0
	if g := mapOutputs(&p, &s).Gauges[0]; g != 567 {
		t.Error("turned needle", g)
	}
}

func TestLines(t *testing.T) {
	if b, ok := unseal(seal("Q")); !ok || b != "Q" {
		t.Error("seal")
	}
	for _, bad := range []string{"", "$", "$*00", "$S,1*00", "S,1*5A", "$S,zz*7C"} {
		if _, _, ok := parseBoard(bad); ok {
			t.Error("let through:", bad)
		}
	}
}

func FuzzBoard(f *testing.F) {
	f.Add("$S,1*4E")
	f.Fuzz(func(t *testing.T, s string) { parseBoard(s) })
}

func TestStoreNames(t *testing.T) {
	t.Setenv("METROPULT_DIR", t.TempDir())
	st, err := openStore()
	if err != nil {
		t.Fatal(err)
	}
	p := defaultProfile()
	for _, bad := range []string{"", "../x", "a/b", ".x", `a\b`, "c:"} {
		p.Name = bad
		if st.save(p) == nil {
			t.Error("saved as", bad)
		}
	}
	p.Name = "Мой пульт"
	if err := st.save(p); err != nil {
		t.Fatal(err)
	}
	if q, err := st.load("Мой пульт"); err != nil || q.Inputs[0].ID != "KV" || len(st.list()) != 1 {
		t.Error(q, err)
	}
}

func TestSessions(t *testing.T) {
	a, b, st := Session{ID: "1"}, Session{ID: "2"}, Session{ID: "3", Studio: true}
	e := newEngine(defaultProfile(), &fakeKeys{}, "")
	for i, c := range []struct {
		pick string
		list []Session
		want string
	}{
		{"", nil, ""},
		{"", []Session{st}, "3"},       // only a Studio: it
		{"", []Session{st, a}, "1"},    // a game goes before a Studio
		{"", []Session{st, a, b}, "1"}, // a second game does not take over
		{"2", []Session{st, a, b}, "2"},
		{"", []Session{st, a}, "1"}, // the chosen one has been closed, one game is left
		{"3", []Session{st, a}, "3"},
		{"", []Session{a, b}, ""}, // closed, two are left: the user must say
	} {
		if c.pick != "" {
			e.choose(c.pick)
		}
		e.setSessions(c.list)
		if e.current() != c.want {
			t.Fatal(i, "got", e.current(), "want", c.want)
		}
	}
}

type fakeKeys struct {
	sync.Mutex
	log   []string
	front bool
}

func (k *fakeKeys) GameInFront(string) bool { k.Lock(); defer k.Unlock(); return k.front }
func (k *fakeKeys) Allowed() bool           { return true }
func (k *fakeKeys) Send(x *Key, down bool) error {
	k.Lock()
	defer k.Unlock()
	k.log = append(k.log, fmt.Sprint(x.ID, down))
	return nil
}
