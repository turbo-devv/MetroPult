// MetroPult reads the telemetry strip of the metro game from the screen and passes it to a driver's desk on Arduino or ESP32.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
)

//go:embed ui.html
var ui embed.FS

var onQuit func()

func main() {
	read := flag.String("read", "", "читать полоску без окна и печатать значения: номер сессии из -list, auto или demo")
	list := flag.Bool("list", false, "показать открытые сессии Roblox и выйти")
	secs := flag.Int("seconds", 10, "сколько секунд читать с -read")
	serve := flag.Bool("serve", false, "без своего окна: напечатать адрес страницы")
	demo := flag.Bool("demo", false, "показать проверочный сигнал вместо игры")
	flag.Parse()
	if *list {
		for _, s := range listSessions() {
			fmt.Println(s.ID, s.Name)
		}
		return
	}
	if *read != "" {
		readOnly(*read, *secs)
		return
	}
	st, err := openStore()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !onlyOne(filepath.Join(filepath.Dir(st.dir), "lock")) {
		sayRunning() // two captures of one window at a time block each other
		return
	}
	p, err := st.load(st.last())
	if err != nil {
		p = defaultProfile()
		if old, err := st.load(p.Name); err == nil {
			p = old
		} else {
			st.save(p)
		}
		st.setLast(p.Name)
	}
	e := newEngine(p, newKeyboard(), filepath.Dir(st.dir))
	if *demo {
		e.choose("demo")
		e.start(openCapture, nil)
	} else {
		e.start(openCapture, listSessions)
	}
	onQuit = e.stop

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b := make([]byte, 16)
	rand.Read(b)
	s := &server{e: e, st: st, token: hex.EncodeToString(b), host: ln.Addr().String()}
	go http.Serve(ln, s)
	url := "http://" + s.host + "/?t=" + s.token
	if *serve {
		fmt.Println(url)
		select {}
	}
	runWindow(url, func() bool { return s.viewers.Load() > 0 })
}

func readOnly(session string, secs int) {
	if session != "demo" && !screenAllowed() {
		askScreen()
	}
	e := newEngine(defaultProfile(), newKeyboard(), "")
	if session == "auto" {
		e.start(openCapture, listSessions)
	} else {
		e.choose(session)
		e.start(openCapture, nil)
	}
	for i := 0; i < secs; i++ {
		time.Sleep(time.Second)
		s := e.snapshot()
		v, _ := json.Marshal(s.Values)
		fmt.Printf("%s | кадров %d, испорчено %d, пропущено %d, в секунду %.1f, место %s\n%s\n", s.Status, s.Frames, s.Bad, s.Lost, s.FPS, s.Rect, v)
	}
}

// server is the page of the window. Only this computer reaches it, and only with the token of this run: a key pressing
// program must not listen to the web pages of a browser.
type server struct {
	e       *Engine
	st      *Store
	token   string
	host    string
	viewers atomic.Int32
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host || (r.URL.Query().Get("t") != s.token && r.Header.Get("X-Token") != s.token) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	fail := func(err error) { http.Error(w, err.Error(), http.StatusBadRequest) }
	name := r.URL.Query().Get("name")
	switch r.Method + " " + r.URL.Path {
	case "GET /":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline'")
		b, _ := ui.ReadFile("ui.html")
		w.Write(b)
	case "GET /config":
		p, _ := s.e.profile()
		reply(map[string]any{"profile": p, "profiles": s.st.list(), "defs": defs, "keys": keys, "controls": catalog.Controls, "trains": catalog.Trains, "ports": serialPorts(),
			"screen": screenAllowed(), "os": runtime.GOOS, "dir": filepath.Dir(s.st.dir)})
	case "POST /profile":
		var p Profile
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&p); err != nil {
			fail(err)
			return
		}
		p.normalize()
		if err := s.st.save(p); err != nil {
			s.e.logf(true, "Профиль не сохранён: %v", err)
			fail(err)
			return
		}
		s.st.setLast(p.Name)
		s.e.setProfile(p)
		reply("ok")
	case "POST /load":
		p, err := s.st.load(name)
		if err != nil {
			fail(err)
			return
		}
		s.st.setLast(p.Name)
		s.e.setProfile(p)
		reply("ok")
	case "POST /delete":
		if p, _ := s.e.profile(); p.Name == name {
			http.Error(w, "этот профиль открыт", http.StatusBadRequest)
			return
		}
		if err := s.st.remove(name); err != nil {
			fail(err)
			return
		}
		reply("ok")
	case "POST /session":
		for _, x := range listSessions() {
			if x.ID == name {
				s.e.choose(name)
				reply("ok")
				return
			}
		}
		http.Error(w, "эта сессия уже закрыта", http.StatusBadRequest)
	case "POST /align":
		s.e.align()
		reply("ok")
	case "POST /ask":
		if name == "screen" {
			askScreen()
		} else {
			askKeys()
		}
		reply("ok")
	case "GET /log":
		s.e.mu.Lock()
		l := append([]LogLine{}, s.e.log...)
		s.e.mu.Unlock()
		reply(l)
	case "GET /events":
		s.viewers.Add(1)
		defer s.viewers.Add(-1)
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			b, _ := json.Marshal(s.e.snapshot())
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	default:
		http.NotFound(w, r)
	}
}
