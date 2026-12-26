package main

// Commands: any switch of the cab is set by a short code typed with keys the game does not use. The game module looks the
// control up by the hash of its id, so a new train needs no change here. The code is described in docs/PROTOCOL.md.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	opOff = iota // let go
	opOn         // press
	_
	_
	opFlip
	opUp
	opDown
	opPos
)

// Control is one switch, button or handle of the cabs. Names are those of its positions, when it has more than two.
type Control struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`
	N     int      `json:"n,omitempty"`
	Names []string `json:"names,omitempty"`
	hash  uint16
}

// Train lists its controls by their places in the catalog.
type Train struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Has  []int  `json:"has"`
}

//go:embed catalog.json
var catalogFile []byte

var catalog struct {
	Controls []Control `json:"controls"`
	Trains   []Train   `json:"trains"`
}
var byHash = map[uint16]*Control{}
var byID = map[string]*Control{}

func init() {
	if err := json.Unmarshal(catalogFile, &catalog); err != nil {
		panic(err)
	}
	for i := range catalog.Controls {
		c := &catalog.Controls[i]
		c.hash = hashOf(c.ID)
		byID[c.ID] = c
		if byHash[c.hash] == nil {
			byHash[c.hash] = c
		}
	}
}

const hashK = 91 // the same as HASH in the game module

// a control that the catalog does not know is called "#" and its hash
func hashOf(id string) uint16 {
	if h, err := strconv.ParseUint(strings.TrimPrefix(id, "#"), 16, 16); err == nil && strings.HasPrefix(id, "#") {
		return uint16(h)
	}
	h := 7
	for _, b := range []byte(id) {
		h = (h*hashK + int(b)) % 65521
	}
	return uint16(h)
}

func idOf(hash uint16) string {
	if c := byHash[hash]; c != nil {
		return c.ID
	}
	return fmt.Sprintf("#%04X", hash)
}

func nameOf(id string) string {
	if c := byID[id]; c != nil {
		return c.Name
	}
	return id
}

var kindNames = [8]string{"", "button", "toggle", "breaker", "rotary", "multi", "handle", ""}

// control is one that the game shows in the present cab
type control struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	pos  int
	at   time.Time
}

// lookAtCab is called with the lock held. The strip tells two controls a frame, so the whole cab takes some seconds.
func (e *Engine) lookAtCab(s *State, now time.Time) {
	if !s.InCab {
		if len(e.cab) > 0 {
			e.cab = map[uint16]control{}
		}
		return
	}
	for _, x := range s.Shown {
		was, known := e.cab[x.Hash]
		c := control{idOf(x.Hash), kindNames[x.Kind&7], int(x.Pos), now}
		if known && was.pos != c.pos {
			e.moved = c.ID
			e.movedN++
		}
		e.cab[x.Hash] = c
	}
	for h, c := range e.cab {
		if now.Sub(c.at) > 40*time.Second { // of the train before
			delete(e.cab, h)
			continue
		}
		s.V["sw:"+c.ID] = float64(c.pos)
	}
}

func (e *Engine) cabList() []control {
	l := make([]control, 0, len(e.cab))
	for _, c := range e.cab {
		l = append(l, c)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	return l
}

type command struct {
	id   string
	op   int
	arg  int
	keep bool // tells a state: may wait until the game can take it, and be repeated
}

func (c command) code() [10]int {
	var d [10]int
	n := int(hashOf(c.id))<<2 | c.arg>>3&3
	for i := 5; i >= 0; i-- {
		d[i] = n & 7
		n >>= 3
	}
	d[6], d[7] = c.op, c.arg&7
	b := make([]byte, 8)
	for i := range b {
		b[i] = byte(d[i])
	}
	k := int(crc16(b) & 63)
	d[8], d[9] = k>>3, k&7
	return d
}

func (in *Input) command(closed bool) (command, bool) {
	c := command{id: in.ID, arg: in.To, keep: true}
	button := strings.HasSuffix(in.ID, "Set")
	if k := byID[in.ID]; k != nil {
		button = k.Kind == "button"
	}
	switch in.Action {
	case "follow", "inverse":
		c.arg = 0
		if closed != (in.Action == "inverse") {
			c.op, c.keep = opOn, !button
		}
		return c, true
	case "pos":
		c.op = opPos
		if !closed { // a sprung position falls back
			c.op, c.arg = opOff, 0
			k := byID[in.ID]
			return c, k != nil && k.Kind == "multi"
		}
		return c, true
	case "flip", "up", "down":
		c.op, c.arg, c.keep = map[string]int{"flip": opFlip, "up": opUp, "down": opDown}[in.Action], 0, false
		return c, closed
	}
	return c, false
}

func (e *Engine) order(c command) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.cmds) < 500 {
		e.cmds = append(e.cmds, c)
	}
}

// align puts the cab into the state of the desk: every switch that shows a state.
func (e *Engine) align() {
	p, _ := e.profile()
	e.mu.Lock()
	in, on := e.inputs, e.synced
	e.mu.Unlock()
	for _, x := range p.Inputs {
		closed := on[0] && in[0].at(x.N) || on[1] && in[1].at(x.N)
		if x.ID == "" || !on[0] && !on[1] || x.Action == "pos" && !closed {
			continue
		}
		if c, ok := x.command(closed); ok && c.keep {
			e.order(c)
		}
	}
}

// why the game cannot take a command now, "" when it can
func (e *Engine) blocked() string {
	s := e.fresh()
	switch {
	case s == nil:
		return "полоска не читается"
	case !s.InCab:
		return "машинист не в кабине"
	case !s.Takes:
		return "игра ещё не умеет принимать команды: нужен новый модуль Telemetry"
	case s.Typing:
		return "в игре открыт чат"
	case !e.kb.GameInFront(e.current()):
		return "окно игры не впереди"
	}
	return ""
}

// waitable leaves what may wait: the newest state of every control.
func waitable(l []command) (keep []command, lost []command) {
	last := map[string]int{}
	for i, c := range l {
		if c.keep {
			last[c.id] = i
		}
	}
	for i, c := range l {
		if !c.keep {
			lost = append(lost, c)
		} else if last[c.id] == i {
			keep = append(keep, c)
		}
	}
	return
}

func (e *Engine) commandLoop() {
	for !e.stopped() {
		time.Sleep(5 * time.Millisecond)
		e.mu.Lock()
		n := len(e.cmds)
		e.mu.Unlock()
		if n == 0 {
			continue
		}
		if why := e.blocked(); why != "" {
			e.mu.Lock()
			keep, lost := waitable(e.cmds)
			e.cmds = keep
			e.mu.Unlock()
			for _, c := range lost {
				e.logf(true, "«%s» не нажато: %s", nameOf(c.id), why)
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		e.mu.Lock()
		l := e.cmds
		if len(l) > 8 {
			l = l[:8]
		}
		e.cmds = e.cmds[len(l):]
		e.mu.Unlock()
		e.carryOut(l)
	}
}

func (e *Engine) carryOut(l []command) {
	for try := 0; try < 3 && len(l) > 0; try++ {
		before := e.fresh()
		if before == nil {
			break
		}
		for _, c := range l {
			if err := e.typeCode(c); err != nil {
				e.logf(true, "Команда не отправлена: %v", err)
				return
			}
		}
		for i := 0; i < 80 && !e.stopped(); i++ {
			time.Sleep(10 * time.Millisecond)
			s := e.fresh()
			if s != nil && int(s.Taken-before.Taken) >= len(l) {
				if s.Answer == 1 {
					e.logf(true, "В этой кабине нет «%s»", nameOf(l[len(l)-1].id))
				} else if s.Answer == 3 {
					e.logf(true, "«%s»: это действие не подходит", nameOf(l[len(l)-1].id))
				}
				if s.Answer != 2 {
					return
				}
				break
			}
		}
		l, _ = waitable(l) // what tells a state may be said twice
	}
	if len(l) > 0 && !e.stopped() {
		e.logf(true, "Игра не подтвердила команду «%s»", nameOf(l[len(l)-1].id))
	}
}

var cmdPause = 4 * time.Millisecond

func (e *Engine) typeCode(c command) error {
	e.typing.Lock()
	defer e.typing.Unlock()
	hit := func(k *Key) error {
		if err := e.kb.Send(k, true); err != nil {
			return err
		}
		time.Sleep(cmdPause)
		err := e.kb.Send(k, false)
		time.Sleep(cmdPause)
		return err
	}
	if err := hit(&cmdStart); err != nil {
		return err
	}
	for _, d := range c.code() {
		if err := hit(&cmdDigits[d]); err != nil {
			return err
		}
	}
	return nil
}
