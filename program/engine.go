package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Capture gives pictures of the Roblox window. Grab returns nil without an error when nothing new has been drawn.
// rect: only this part is needed (the frame keeps the size of the part), an empty one means the whole window.
type Capture interface {
	Grab(rect image.Rectangle) (*Frame, error)
	Close()
}

// Session is one running Roblox: the game or a Studio. ID is the number of its process.
type Session struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Studio bool   `json:"studio"`
}

// Keyboard presses keys in the game window, and only there.
type Keyboard interface {
	GameInFront(session string) bool
	Allowed() bool
	Send(k *Key, down bool) error
}

// Link is a way to the board.
type Link interface {
	Name() string
	Write(line string) error
	Close()
}

type LogLine struct {
	Time string `json:"t"`
	Text string `json:"text"`
	Bad  bool   `json:"bad"`
}

type LinkStatus struct {
	On    bool   `json:"on"`
	Text  string `json:"text"`
	OK    bool   `json:"ok"`
	Board string `json:"board"`
	Sent  int    `json:"sent"`
}

type Engine struct {
	mu      sync.Mutex
	p       Profile
	gen     int // grows with every change of the profile
	state   *State
	stateAt time.Time
	rect    image.Rectangle
	status  string
	statOK  bool
	frames  int
	bad     int
	lost    int // numbers of frames that were never seen
	fps     float64
	out     Outputs
	links   [2]LinkStatus // serial, udp
	inputs  [2]Contacts   // contacts of the desk by link
	synced  [2]bool       // the first report after a connection only tells where the switches stand
	log     []LogLine
	logN    int
	logFile *os.File
	kb      Keyboard
	held    map[string]int
	typing  sync.Mutex // one hand on the keyboard: a command is not to be mixed with other keys
	cmds    []command
	cab     map[uint16]control
	moved   string // the control of the game that moved last, "" when none yet
	movedN  int
	touched int // the contact that closed last
	touchN  int
	quit    chan struct{}

	sessions []Session
	session  string // the one that is read and gets the keys, "" when none
	picked   bool   // by the user, not by itself
}

func newEngine(p Profile, kb Keyboard, logDir string) *Engine {
	e := &Engine{p: p, kb: kb, held: map[string]int{}, cab: map[uint16]control{}, touched: -1, quit: make(chan struct{}), status: "Запуск"}
	if logDir != "" {
		name := filepath.Join(logDir, "metropult.log")
		if st, err := os.Stat(name); err == nil && st.Size() > 1<<20 {
			os.Rename(name, name+".old")
		}
		e.logFile, _ = os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	return e
}

func (e *Engine) logf(bad bool, f string, a ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := fmt.Sprintf(f, a...)
	if n := len(e.log); n > 0 && e.log[n-1].Text == t {
		return
	}
	now := time.Now()
	e.log = append(e.log, LogLine{now.Format("15:04:05"), t, bad})
	if len(e.log) > 300 {
		e.log = e.log[len(e.log)-300:]
	}
	e.logN++
	if e.logFile != nil {
		fmt.Fprintln(e.logFile, now.Format("2006-01-02 15:04:05"), t)
	}
}

func (e *Engine) setStatus(ok bool, t string) {
	e.mu.Lock()
	changed := e.status != t
	e.status, e.statOK = t, ok
	e.mu.Unlock()
	if changed {
		e.logf(!ok, "%s", t)
	}
}

func (e *Engine) profile() (Profile, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.p, e.gen
}

func (e *Engine) setProfile(p Profile) {
	p.normalize()
	e.releaseAll()
	e.mu.Lock()
	e.p = p
	e.gen++
	e.mu.Unlock()
}

// fresh is the last state when it is not older than a second.
func (e *Engine) fresh() *State {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state == nil || time.Since(e.stateAt) > time.Second {
		return nil
	}
	return e.state
}

// list is nil when the session is given from outside
func (e *Engine) start(open func(session string) (Capture, error), list func() []Session) {
	if list != nil {
		e.setSessions(list())
		go func() {
			for !e.stopped() {
				time.Sleep(time.Second)
				e.setSessions(list())
			}
		}()
	}
	go e.readLoop(open)
	go e.sendLoop()
	go e.linkLoop(0)
	go e.linkLoop(1)
	go e.focusLoop()
	go e.commandLoop()
}

func (e *Engine) stop() {
	close(e.quit)
	e.releaseAll()
	time.Sleep(50 * time.Millisecond)
}

func (e *Engine) stopped() bool {
	select {
	case <-e.quit:
		return true
	default:
		return false
	}
}

func (e *Engine) current() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.session
}

// setSessions takes the only running game by itself. With several of them the user chooses.
func (e *Engine) setSessions(l []Session) {
	e.mu.Lock()
	e.sessions = l
	id, picked, there := e.session, e.picked, false
	var games []Session
	for _, s := range l {
		there = there || s.ID == id
		if !s.Studio {
			games = append(games, s)
		}
	}
	if !there {
		id, picked = "", false
	}
	if len(games) == 0 {
		games = l
	}
	if !picked && len(games) == 1 {
		id = games[0].ID
	}
	e.take(id, picked)
}

// choose is the choice of the user.
func (e *Engine) choose(id string) {
	e.mu.Lock()
	e.take(id, true)
}

// take is called with the lock held and opens it.
func (e *Engine) take(id string, picked bool) {
	other := id != e.session
	if other {
		e.state, e.frames, e.bad, e.lost, e.fps = nil, 0, 0, 0, 0
		e.cmds, e.cab = nil, map[uint16]control{}
	}
	e.session, e.picked = id, picked
	e.mu.Unlock()
	if other {
		e.releaseAll()
	}
}

// Reading the strip -----------------------------------------------------------------------
func (e *Engine) readLoop(open func(string) (Capture, error)) {
	var cp Capture
	src := ""
	var lastSearch, lastGood, second, opened, lastFrame time.Time
	locked := false
	misses, inSecond := 0, 0
	for !e.stopped() {
		id := e.current()
		if cp != nil && src != id {
			cp.Close()
			cp, locked, lastGood = nil, false, time.Time{}
		}
		if id == "" {
			e.mu.Lock()
			n := len(e.sessions)
			e.mu.Unlock()
			if n == 0 {
				e.setStatus(false, "Roblox не запущен: откройте игру")
			} else {
				e.setStatus(false, "Выберите сессию Roblox")
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if cp == nil {
			c, err := open(id)
			if err != nil {
				e.setStatus(false, err.Error())
				time.Sleep(time.Second)
				continue
			}
			if src != id {
				e.setStatus(true, "Ищу полоску")
			}
			cp, src, opened = c, id, time.Now()
		}
		var want image.Rectangle
		if locked {
			want = e.rect
		} else if time.Since(lastSearch) < 200*time.Millisecond {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		f, err := cp.Grab(want)
		if err != nil {
			e.setStatus(false, err.Error())
			cp.Close()
			cp, locked = nil, false
			time.Sleep(time.Second)
			continue
		}
		if f == nil {
			if time.Since(later(opened, lastFrame)) > 3*time.Second { // the system gives no pictures: ask it anew
				cp.Close()
				cp, locked = nil, false
				e.setStatus(false, "Картинка окна не меняется: игра свёрнута или стоит")
				continue
			}
			if locked && time.Since(lastGood) > 2*time.Second {
				locked = false
			}
			time.Sleep(8 * time.Millisecond)
			continue
		}
		lastFrame = time.Now()
		var data []byte
		if locked {
			data, err = readAt(f, image.Rect(0, 0, want.Dx(), want.Dy()))
			if err != nil {
				misses++
				e.mu.Lock()
				e.bad++
				e.mu.Unlock()
				if misses >= 3 {
					locked = false
				}
				continue
			}
		} else {
			lastSearch = time.Now()
			var r image.Rectangle
			r, data, err = findStrip(f)
			if err != nil {
				if time.Since(lastGood) > time.Second {
					if err == errNoStrip {
						err = fmt.Errorf("Полоска не видна: включите её в игре (F2, Пульт / телеметрия)")
					}
					e.setStatus(false, err.Error())
				}
				continue
			}
			e.mu.Lock()
			e.rect = r
			e.mu.Unlock()
			locked = true
		}
		misses = 0
		lastGood = time.Now()
		s := parse(data)
		e.mu.Lock()
		if e.session != id { // another session was chosen meanwhile
			e.mu.Unlock()
			continue
		}
		if e.state != nil && s.Counter != e.state.Counter && lastGood.Sub(e.stateAt) < time.Second {
			e.lost += int(s.Counter - e.state.Counter - 1)
		}
		if e.state == nil || s.Counter != e.state.Counter {
			e.frames++
			inSecond++
		}
		e.lookAtCab(&s, lastGood)
		e.state, e.stateAt = &s, lastGood
		if d := lastGood.Sub(second).Seconds(); d >= 1 {
			e.fps = float64(inSecond) / d
			inSecond, second = 0, lastGood
		}
		e.mu.Unlock()
		if s.InCab {
			e.setStatus(true, "Данные идут")
		} else {
			e.setStatus(true, "Полоска читается, машинист не в кабине")
		}
	}
	if cp != nil {
		cp.Close()
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Sending --------------------------------------------------------------------------------
var outLinks struct {
	sync.Mutex
	l [2]Link
}

func (e *Engine) sendLoop() {
	seq := byte(0)
	for !e.stopped() {
		p, _ := e.profile()
		time.Sleep(time.Second / time.Duration(p.Rate))
		s := e.fresh()
		if s != nil && !s.InCab {
			s = nil // out of the cab the desk is dark
		}
		o := mapOutputs(&p, s)
		seq++
		line := o.line(seq)
		e.mu.Lock()
		e.out = o
		e.mu.Unlock()
		outLinks.Lock()
		ls := outLinks.l
		outLinks.Unlock()
		for i, l := range ls {
			if l == nil {
				continue
			}
			if err := l.Write(line); err != nil {
				e.dropLink(i, l, err)
			} else {
				e.mu.Lock()
				e.links[i].Sent++
				e.mu.Unlock()
			}
		}
	}
}

func (e *Engine) dropLink(i int, l Link, err error) {
	outLinks.Lock()
	mine := outLinks.l[i] == l
	if mine {
		outLinks.l[i] = nil
	}
	outLinks.Unlock()
	if !mine {
		return
	}
	l.Close()
	e.releaseAll()
	e.mu.Lock()
	e.links[i].OK, e.links[i].Text, e.links[i].Board = false, "Связь прервана", ""
	e.inputs[i], e.synced[i] = Contacts{}, false
	e.mu.Unlock()
	if err != nil {
		e.logf(true, "%s: %v", l.Name(), err)
	}
}

func (e *Engine) linkLoop(i int) {
	key := ""
	for ; !e.stopped(); time.Sleep(300 * time.Millisecond) {
		p, _ := e.profile()
		on, k := p.SerialOn && p.Port != "", fmt.Sprint(p.Port, "@", p.Baud)
		if i == 1 {
			on, k = p.UDPOn && p.Host != "", fmt.Sprint(p.Host, ":", p.UDPPort)
		}
		outLinks.Lock()
		cur := outLinks.l[i]
		outLinks.Unlock()
		if cur != nil && (!on || k != key) {
			e.dropLink(i, cur, nil)
			cur = nil
		}
		e.mu.Lock()
		e.links[i].On = on
		if !on {
			e.links[i].Text, e.links[i].OK = "Выключено", false
		}
		e.mu.Unlock()
		if !on || cur != nil {
			continue
		}
		var l Link
		var err error
		recv := func(line string) { e.onLine(i, line) }
		lost := func(l Link, err error) { e.dropLink(i, l, err) }
		if i == 0 {
			l, err = openSerial(p.Port, p.Baud, recv, lost)
		} else {
			l, err = openUDP(p.Host, p.UDPPort, recv)
		}
		if err != nil {
			e.mu.Lock()
			e.links[i].Text, e.links[i].OK = err.Error(), false
			e.mu.Unlock()
			e.logf(true, "%s: %v", k, err)
			time.Sleep(1500 * time.Millisecond)
			continue
		}
		key = k
		outLinks.Lock()
		outLinks.l[i] = l
		outLinks.Unlock()
		e.mu.Lock()
		e.links[i] = LinkStatus{On: true, OK: true, Text: "Открыто, жду ответа платы"}
		e.mu.Unlock()
		e.logf(false, "%s: открыто", l.Name())
		go func() { // the board restarts when its port opens: ask until it answers
			for n := 0; n < 10 && !e.stopped(); n++ {
				e.mu.Lock()
				done := e.links[i].Board != "" || !e.links[i].OK
				e.mu.Unlock()
				if done {
					return
				}
				l.Write(seal("Q"))
				time.Sleep(time.Second)
			}
		}()
	}
	outLinks.Lock()
	l := outLinks.l[i]
	outLinks.l[i] = nil
	outLinks.Unlock()
	if l != nil {
		l.Close()
	}
}

// The desk's contacts ----------------------------------------------------------------------
func (e *Engine) onLine(i int, line string) {
	kind, a, ok := parseBoard(line)
	if !ok {
		return // the bootloader talks nonsense after a reset
	}
	if kind == "H" {
		e.mu.Lock()
		was := e.links[i].Board
		e.links[i].Board, e.links[i].Text = a[1], "Плата: "+a[1]
		e.mu.Unlock()
		if was != a[1] {
			e.logf(false, "Плата ответила: %s", a[1])
		}
		return
	}
	now, _ := parseContacts(a[0])
	p, _ := e.profile()
	e.mu.Lock()
	was, synced := e.inputs[i], e.synced[i]
	e.inputs[i], e.synced[i] = now, true
	for n := 0; synced && n < nContacts; n++ {
		if now.at(n) && !was.at(n) {
			e.touched = n
			e.touchN++
		}
	}
	e.mu.Unlock()
	if !synced || !p.KeysOn {
		return
	}
	for n := 0; n < nContacts; n++ {
		if was.at(n) != now.at(n) {
			e.contact(&p, n, now.at(n))
		}
	}
}

func (e *Engine) contact(p *Profile, n int, down bool) {
	for _, in := range p.Inputs {
		if in.N != n {
			continue
		}
		if in.ID != "" {
			if c, ok := in.command(down); ok {
				e.order(c)
			}
			continue
		}
		switch in.Action {
		case "hold":
			e.press(in.Key, down)
		case "tap":
			if down {
				go e.tap(in.Key)
			}
		case "change":
			go e.tap(in.Key)
		}
	}
}

func (e *Engine) press(id string, down bool) {
	k := keyByID(id)
	if k == nil {
		return
	}
	e.mu.Lock()
	n := e.held[id]
	if down {
		e.held[id] = n + 1
	} else if n > 0 {
		e.held[id] = n - 1
	}
	e.mu.Unlock()
	if down && n > 0 || !down && n != 1 {
		return
	}
	if s := e.fresh(); down && s != nil && s.Typing {
		e.mu.Lock()
		e.held[id] = 0
		e.mu.Unlock()
		e.logf(true, "Клавиша %s не нажата: в игре открыт чат", id)
		return
	}
	if down && !e.kb.GameInFront(e.current()) {
		e.mu.Lock()
		e.held[id] = 0
		e.mu.Unlock()
		e.logf(true, "Клавиша %s не нажата: окно игры не впереди", id)
		return
	}
	e.typing.Lock()
	err := e.kb.Send(k, down)
	e.typing.Unlock()
	if err != nil {
		e.logf(true, "Клавиша %s: %v", id, err)
	}
}

func (e *Engine) tap(id string) {
	e.press(id, true)
	time.Sleep(60 * time.Millisecond)
	e.press(id, false)
}

func (e *Engine) releaseAll() {
	e.mu.Lock()
	ids := []string{}
	for id, n := range e.held {
		if n > 0 {
			ids = append(ids, id)
		}
		e.held[id] = 0
	}
	e.mu.Unlock()
	for _, id := range ids {
		e.kb.Send(keyByID(id), false)
	}
}

// a key must not stay pressed when the player goes to another window
func (e *Engine) focusLoop() {
	for !e.stopped() {
		time.Sleep(150 * time.Millisecond)
		e.mu.Lock()
		any := false
		for _, n := range e.held {
			any = any || n > 0
		}
		e.mu.Unlock()
		if any && !e.kb.GameInFront(e.current()) {
			e.releaseAll()
		}
	}
}

// Snapshot is what the window shows ten times a second.
type Snapshot struct {
	Status string             `json:"status"`
	OK     bool               `json:"ok"`
	InCab  bool               `json:"inCab"`
	Test   bool               `json:"test"`
	Values map[string]float64 `json:"values"`
	Frames int                `json:"frames"`
	Bad    int                `json:"bad"`
	Lost   int                `json:"lost"`
	FPS    float64            `json:"fps"`
	Rect   string             `json:"rect"`
	Out    Outputs            `json:"out"`
	Links  [2]LinkStatus      `json:"links"`
	Inputs []int              `json:"inputs"`
	Keys   bool               `json:"keysAllowed"`
	LogN   int                `json:"logN"`

	Sessions []Session `json:"sessions"`
	Session  string    `json:"session"`

	Cab     []control `json:"cab"` // the controls of the cab, their positions are in Values under "sw:" + id
	Takes   bool      `json:"takes"`
	Waiting int       `json:"waiting"`
	Moved   string    `json:"moved"`
	MovedN  int       `json:"movedN"`
	Touched int       `json:"touched"`
	TouchN  int       `json:"touchN"`
}

func (e *Engine) snapshot() Snapshot {
	allowed := e.kb.Allowed()
	s := e.fresh()
	e.mu.Lock()
	defer e.mu.Unlock()
	r := Snapshot{Status: e.status, OK: e.statOK, Frames: e.frames, Bad: e.bad, Lost: e.lost, Out: e.out, Links: e.links, Inputs: []int{}, Keys: allowed, LogN: e.logN, Sessions: append([]Session{}, e.sessions...), Session: e.session,
		Cab: e.cabList(), Waiting: len(e.cmds), Moved: e.moved, MovedN: e.movedN, Touched: e.touched, TouchN: e.touchN}
	if s != nil {
		r.InCab, r.Test, r.Values, r.FPS, r.Takes = s.InCab, s.Test, s.V, e.fps, s.Takes
		r.Rect = fmt.Sprintf("%d, %d, %d x %d", e.rect.Min.X, e.rect.Min.Y, e.rect.Dx(), e.rect.Dy())
	}
	for i := 0; i < nContacts; i++ {
		if e.inputs[0].at(i) || e.inputs[1].at(i) {
			r.Inputs = append(r.Inputs, i)
		}
	}
	return r
}
