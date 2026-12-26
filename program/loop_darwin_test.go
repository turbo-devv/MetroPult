package main

// The whole way without hardware: drawn strip -> reader -> mapping -> pseudo terminal or UDP -> the real sketch, compiled
// for this computer with stand-ins (firmware/test) -> its pins; its contacts -> keys (recorded, not pressed).
// METROPULT_FW is the folder firmware/test/build.sh built into.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func (k *fakeKeys) take() string {
	k.Lock()
	defer k.Unlock()
	s := strings.Join(k.log, " ")
	k.log = nil
	return s
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("not seen: ", what)
}

func TestLoopback(t *testing.T) {
	fw := os.Getenv("METROPULT_FW")
	if fw == "" {
		t.Skip("METROPULT_FW is not set")
	}
	for _, c := range []struct {
		name, exe string
		udp       bool
		pin       int
		first     int // the number of its contact
		dark      string
	}{
		{"serial, Arduino sketch", "host_arduino", false, 54, 0, "G 600 600 0 0 -1 -1 -1 -1 L 00000"},
		{"serial, Due sketch", "host_due", false, 56, 2, "G 600 600 600 600 0 0 0 0 L 00000000000000000000"},
		{"serial, matrix", "host_matrix", false, 100, 6, "G 600 600 0 0 -1 -1 -1 -1 L 00000"},
		{"UDP, ESP32 sketch", "host_esp32", true, 15, 0, "G 491 491 491 491 0 -1 -1 -1 L 00000"}} {
		t.Run(c.name, func(t *testing.T) {
			p := defaultProfile()
			p.KeysOn = true
			p.Inputs = []Input{{N: c.first, Action: "hold", Key: "Space"}, {N: c.first + 1, Action: "tap", Key: "4"}, {N: c.first + 2, Action: "follow", ID: "VUD1Toggle"}}
			var args []string
			var files []*os.File
			t.Parallel()
			env := os.Environ()
			if c.udp {
				p.UDPOn, p.Host, p.UDPPort = true, "127.0.0.1", 42107
				env = append(env, "MP_UDP=42107")
			} else {
				m, sl, name, err := openPTY()
				if err != nil {
					t.Fatal(err)
				}
				mf := os.NewFile(uintptr(m), "board")
				defer mf.Close()
				defer os.NewFile(uintptr(sl), "slave").Close()
				p.SerialOn, p.Port = true, name
				args = []string{"/dev/fd/3"}
				files = []*os.File{mf}
			}
			cmd := exec.Command(filepath.Join(fw, c.exe), args...)
			cmd.Env, cmd.ExtraFiles, cmd.Stderr = env, files, os.Stderr
			in, _ := cmd.StdinPipe()
			out, _ := cmd.StdoutPipe()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
			var mu sync.Mutex
			last, changes := "", 0
			go func() {
				for sc := bufio.NewScanner(out); sc.Scan(); {
					mu.Lock()
					last = sc.Text()
					changes++
					mu.Unlock()
				}
			}()
			kb := &fakeKeys{front: true}
			e := newEngine(p, kb, "")
			e.choose("demo")
			e.start(openCapture, nil)
			defer func() { // what the program itself has to say about a failure
				if !t.Failed() {
					return
				}
				e.mu.Lock()
				for _, l := range e.log {
					t.Log(l.Time, l.Text)
				}
				e.mu.Unlock()
				x := e.snapshot()
				t.Logf("fps %.1f frames %d bad %d lost %d links %+v", x.FPS, x.Frames, x.Bad, x.Lost, x.Links)
				mu.Lock()
				t.Log("changes", changes, "last", last)
				mu.Unlock()
			}()
			i := b2i(c.udp)
			wait(t, "the answer of the board", func() bool { return e.snapshot().Links[i].Board != "" })
			wait(t, "moving needles", func() bool { mu.Lock(); defer mu.Unlock(); return changes > 15 })
			// the needle of the sketch follows the speed
			wait(t, "the right speed", func() bool {
				s := e.snapshot()
				var g int
				mu.Lock()
				fmt.Sscanf(last, "G %d", &g)
				mu.Unlock()
				want := 600 + 18*s.Values["speed"]
				got := float64(g)
				if c.udp {
					got = float64(g) * 20000 / 16384
				}
				return s.Values["speed"] > 5 && got > want-40 && got < want+40
			})
			kb.take()
			io.WriteString(in, fmt.Sprintf("press %d\n", c.pin))
			wait(t, "key down", func() bool { return kb.take() == "Spacetrue" })
			io.WriteString(in, fmt.Sprintf("release %d\n", c.pin))
			wait(t, "key up", func() bool { return kb.take() == "Spacefalse" })
			io.WriteString(in, fmt.Sprintf("press %d\n", c.pin+1))
			time.Sleep(300 * time.Millisecond)
			if got := kb.take(); got != "4true 4false" {
				t.Error("tap:", got)
			}
			// a switch of the cab: the code for on, then for off
			for _, x := range []struct {
				word string
				op   int
			}{{"press", opOn}, {"release", opOff}} {
				io.WriteString(in, fmt.Sprintf("%s %d\n", x.word, c.pin+2))
				want := typed(command{id: "VUD1Toggle", op: x.op})
				got := ""
				wait(t, "the code of the switch", func() bool {
					got += kb.take() + " "
					return strings.Contains(strings.Join(strings.Fields(got), " "), want)
				})
				time.Sleep(50 * time.Millisecond)
			}
			// the demo confirms nothing: the program repeats the state and gives up
			wait(t, "giving up", func() bool {
				e.mu.Lock()
				defer e.mu.Unlock()
				n := 0
				for _, l := range e.log {
					if strings.Contains(l.Text, "не подтвердила") {
						n++
					}
				}
				return n > 0 && len(e.cmds) == 0
			})
			time.Sleep(3 * time.Second)
			kb.take()
			// another window in front: the held key goes up, new ones are not pressed
			io.WriteString(in, fmt.Sprintf("press %d\n", c.pin))
			wait(t, "key down", func() bool { return kb.take() == "Spacetrue" })
			kb.Lock()
			kb.front = false
			kb.Unlock()
			wait(t, "key let go", func() bool { return kb.take() == "Spacefalse" })
			io.WriteString(in, fmt.Sprintf("release %d\npress %d\n", c.pin, c.pin))
			time.Sleep(300 * time.Millisecond)
			if got := kb.take(); strings.Contains(got, "true") {
				t.Error("pressed in another window:", got)
			}
			s := e.snapshot()
			if s.Bad != 0 || s.Lost != 0 {
				t.Errorf("frames %d, bad %d, lost %d", s.Frames, s.Bad, s.Lost)
			}
			// the program goes: the desk is dark after a second
			e.stop()
			wait(t, "a dark desk", func() bool { mu.Lock(); defer mu.Unlock(); return last == c.dark })
		})
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
