package main

import (
	"fmt"
	"strings"
	"testing"
)

// typed is what the keyboard gets for one command.
func typed(c command) string {
	l := []string{"*true", "*false"}
	for _, d := range c.code() {
		l = append(l, cmdDigits[d].ID+"true", cmdDigits[d].ID+"false")
	}
	return strings.Join(l, " ")
}

// fromGameCodes: the game took these codes in a playtest and moved the handles.
func TestCodes(t *testing.T) {
	for i, c := range catalog.Controls {
		for _, d := range catalog.Controls[:i] {
			if c.hash == d.hash {
				t.Error("one code for two controls:", c.ID, d.ID)
			}
		}
	}
	for _, tr := range catalog.Trains {
		if len(tr.Has) < 4 || catalog.Controls[tr.Has[0]].ID != "KV" {
			t.Error("train", tr.ID, tr.Has)
		}
	}
	for text, want := range fromGameCodes {
		var id string
		var op, arg int
		fmt.Sscanf(text, "%s %d %d", &id, &op, &arg)
		if got := fmt.Sprint(command{id: id, op: op, arg: arg}.code()); got != want {
			t.Errorf("%s: %s, the game wants %s", text, got, want)
		}
	}
	if hashOf("#0F2A") != 0x0F2A {
		t.Error("a control without a name")
	}
}

func TestInputsToCommands(t *testing.T) {
	for _, c := range []struct {
		in     Input
		closed bool
		want   string
	}{
		{Input{Action: "follow", ID: "VUD1Toggle"}, true, "{VUD1Toggle 1 0 true}"},
		{Input{Action: "follow", ID: "VUD1Toggle"}, false, "{VUD1Toggle 0 0 true}"},
		{Input{Action: "inverse", ID: "VUD1Toggle"}, false, "{VUD1Toggle 1 0 true}"},
		{Input{Action: "follow", ID: "KDLSet"}, true, "{KDLSet 1 0 false}"}, // a push is not repeated
		{Input{Action: "follow", ID: "KDLSet"}, false, "{KDLSet 0 0 true}"}, // letting go must arrive
		{Input{Action: "flip", ID: "VUD1Toggle"}, true, "{VUD1Toggle 4 0 false}"},
		{Input{Action: "flip", ID: "VUD1Toggle"}, false, ""},
		{Input{Action: "pos", ID: "KV", To: 6}, true, "{KV 7 6 true}"},
		{Input{Action: "pos", ID: "KV", To: 6}, false, ""},
		{Input{Action: "up", ID: "CRANE"}, true, "{CRANE 5 0 false}"},
	} {
		got := ""
		if x, ok := c.in.command(c.closed); ok {
			got = fmt.Sprint(x)
		}
		if got != c.want {
			t.Errorf("%+v %v: %s, want %s", c.in, c.closed, got, c.want)
		}
	}
	a, b, push := command{id: "A", op: opOn, keep: true}, command{id: "A", op: opOff, keep: true}, command{id: "B", op: opOn}
	if keep, lost := waitable([]command{a, push, b}); fmt.Sprint(keep, lost) != fmt.Sprint([]command{b}, []command{push}) {
		t.Error(keep, lost)
	}
}

func TestContactsAndLamps(t *testing.T) {
	c, ok := parseContacts("80000000000000000000000000000001")
	if !ok || !c.at(0) || !c.at(127) || c.at(1) || c.at(64) {
		t.Error(c, ok)
	}
	if c, ok = parseContacts("21"); !ok || !c.at(5) || !c.at(0) || c.at(64) {
		t.Error("short", c, ok)
	}
	if _, ok = parseContacts(strings.Repeat("0", 33)); ok {
		t.Error("too long")
	}
	p := defaultProfile()
	if n := strings.Count(mapOutputs(&p, nil).line(1), ","); n != 11 {
		t.Error("the line of version 1.0 has changed:", n)
	}
	p.Lamps[40] = "sw:VUD1Toggle"
	s := State{InCab: true, V: map[string]float64{"sw:VUD1Toggle": 1}}
	if l := mapOutputs(&p, &s).line(1); !strings.Contains(l, ",00000000,0,00000100*") {
		t.Error(l)
	}
}

func TestOldProfile(t *testing.T) {
	p := Profile{Inputs: []Input{{N: 7, Action: "rev", To: 1}, {N: 0, Action: "tap", Key: "4"}}, Lamps: make([]string, 32)}
	p.normalize()
	if fmt.Sprint(p.Inputs) != "[{7 pos  2 REV} {0 tap 4 0 }]" || len(p.Lamps) != nLamps {
		t.Error(p.Inputs, len(p.Lamps))
	}
}

var fromGameCodes = map[string]string{
	"REV 7 2":   "[7 6 0 1 5 0 7 2 0 2]",
	"KV 7 4":    "[7 7 2 6 7 0 7 4 3 1]",
	"CRANE 7 3": "[1 1 7 7 4 4 7 3 3 4]",
}
