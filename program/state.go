package main

import (
	"encoding/binary"
	"math"
	"math/bits"
	"time"
)

// Def names one value of the game. Kind: "num" for a gauge, "bool" for a lamp.
type Def struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Kind string  `json:"kind"`
	Unit string  `json:"unit,omitempty"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	bit  int
}

var defs = []Def{
	{ID: "speed", Name: "Скорость", Kind: "num", Unit: "км/ч", Max: 100},
	{ID: "limit", Name: "Допустимая скорость", Kind: "num", Unit: "км/ч", Max: 100},
	{ID: "nextLimit", Name: "Следующая допустимая", Kind: "num", Unit: "км/ч", Max: 100},
	{ID: "arsCode", Name: "Код АРС", Kind: "num", Max: 8},
	{ID: "nm", Name: "Напорная магистраль", Kind: "num", Unit: "атм", Max: 16},
	{ID: "tm", Name: "Тормозная магистраль", Kind: "num", Unit: "атм", Max: 10},
	{ID: "tc", Name: "Тормозные цилиндры", Kind: "num", Unit: "атм", Max: 6},
	{ID: "current", Name: "Ток двигателей", Kind: "num", Unit: "А", Min: -500, Max: 500},
	{ID: "hv", Name: "Контактный рельс", Kind: "num", Unit: "В", Max: 1000},
	{ID: "battery", Name: "Батарея", Kind: "num", Unit: "В", Max: 150},
	{ID: "kv", Name: "Контроллер", Kind: "num", Min: -3, Max: 3},
	{ID: "rev", Name: "Реверсор", Kind: "num", Min: -1, Max: 1},
	{ID: "valve", Name: "Кран машиниста", Kind: "num", Min: 1, Max: 5},
	{ID: "rk", Name: "Позиция реостатного контроллера", Kind: "num", Max: 18},
	{ID: "doorsL", Name: "Открыто дверей слева, вагонов", Kind: "num", Max: 8},
	{ID: "doorsR", Name: "Открыто дверей справа, вагонов", Kind: "num", Max: 8},
	{ID: "w18", Name: "Накал лампы РП", Kind: "num", Unit: "%", Max: 100},

	{ID: "inCab", Name: "В кабине", Kind: "bool", bit: -1},
	{ID: "limitKnown", Name: "Скорость АРС известна", Kind: "bool", bit: -1},
	{ID: "L_RP", Name: "РП (перегрузка)", Kind: "bool", bit: 0},
	{ID: "L_LSN", Name: "ЛСН", Kind: "bool", bit: 1},
	{ID: "GreenRPLight", Name: "Зелёная РП", Kind: "bool", bit: 2},
	{ID: "L_LhRK", Name: "ЛхРК (реостатный контроллер)", Kind: "bool", bit: 3},
	{ID: "L_LSD", Name: "ЛСД (двери закрыты)", Kind: "bool", bit: 4},
	{ID: "CabinHeatLight", Name: "Печь кабины", Kind: "bool", bit: 5},
	{ID: "L_LST", Name: "ЛСТ (тормоз)", Kind: "bool", bit: 6},
	{ID: "PneumoLight", Name: "Пневмотормоз", Kind: "bool", bit: 7},
	{ID: "L_LVD", Name: "ЛВД (ход)", Kind: "bool", bit: 8},
	{ID: "L_LN", Name: "ЛН (направление)", Kind: "bool", bit: 9},
	{ID: "AVULight", Name: "АВУ", Kind: "bool", bit: 10},
	{ID: "L_LKT", Name: "ЛКТ (контроль тормоза)", Kind: "bool", bit: 11},
	{ID: "L_LKVD", Name: "ЛКВД", Kind: "bool", bit: 12},
	{ID: "ring", Name: "Звонок АРС", Kind: "bool", bit: 13},
	{ID: "L_LRS", Name: "ЛРС", Kind: "bool", bit: 14},
	{ID: "ARS_OCh", Name: "АРС ОЧ", Kind: "bool", bit: 15},
	{ID: "ARS_0", Name: "АРС 0", Kind: "bool", bit: 16},
	{ID: "ARS_40", Name: "АРС 40", Kind: "bool", bit: 17},
	{ID: "ARS_60", Name: "АРС 60", Kind: "bool", bit: 18},
	{ID: "ARS_70", Name: "АРС 70", Kind: "bool", bit: 19},
	{ID: "ARS_80", Name: "АРС 80", Kind: "bool", bit: 20},
	{ID: "OhSigLamp", Name: "Охранная сигнализация", Kind: "bool", bit: 21},
	{ID: "rkMove", Name: "РК вращается", Kind: "bool", bit: 22},
	{ID: "CustomD", Name: "Информатор: последняя", Kind: "bool", bit: 23},
	{ID: "CustomE", Name: "Информатор: правые двери", Kind: "bool", bit: 24},
	{ID: "CustomF", Name: "Информатор: настройка", Kind: "bool", bit: 25},
	{ID: "CustomG", Name: "Информатор: говорит", Kind: "bool", bit: 26},
	{ID: "powered", Name: "Питание цепей управления", Kind: "bool", bit: 32},
	{ID: "arsOn", Name: "АРС включена", Kind: "bool", bit: 33},
	{ID: "speedOn", Name: "Указатель скорости включён", Kind: "bool", bit: 34},
	{ID: "lk", Name: "Линейные контакторы", Kind: "bool", bit: 35},
	{ID: "asm", Name: "Электротормоз собран", Kind: "bool", bit: 36},
	{ID: "horn", Name: "Тифон", Kind: "bool", bit: 37},
	{ID: "epk", Name: "ЭПК сработал", Kind: "bool", bit: 38},
	{ID: "derailed", Name: "Сход", Kind: "bool", bit: 39},
	{ID: "head", Name: "Фары", Kind: "bool", bit: 40},
	{ID: "tail", Name: "Красные огни", Kind: "bool", bit: 41},
	{ID: "salon", Name: "Свет в салоне", Kind: "bool", bit: 42},
	{ID: "mk", Name: "Компрессор", Kind: "bool", bit: 43},
	{ID: "cabLight", Name: "Свет в кабине", Kind: "bool", bit: 44},
	{ID: "panelLight", Name: "Подсветка пульта", Kind: "bool", bit: 45},
	{ID: "wiper", Name: "Стеклоочиститель", Kind: "bool", bit: 46},
	{ID: "red", Name: "Красные с обеих сторон", Kind: "bool", bit: 47},
	{ID: "emer", Name: "Аварийное освещение", Kind: "bool", bit: 48},
	{ID: "bvOff", Name: "БВ отключён", Kind: "bool", bit: 49},
	{ID: "park", Name: "Стояночный тормоз", Kind: "bool", bit: 50},
	{ID: "emerg", Name: "Аварийный режим", Kind: "bool", bit: 51},
}

// State is one decoded frame.
type State struct {
	Counter byte
	InCab   bool
	Test    bool
	Typing  bool // the player writes in the chat: keys would land there
	Takes   bool // the game understands commands
	Taken   byte // commands taken so far
	Answer  byte // to the last one: 0 done, 1 no such control, 2 damaged, 3 refused
	Shown   []Shown
	V       map[string]float64
}

// Shown is one control of the cab as the strip tells it, two in every frame.
type Shown struct {
	Hash uint16
	Kind byte
	Pos  byte
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func parse(d []byte) State {
	u16 := func(i int) float64 { return float64(binary.LittleEndian.Uint16(d[i:])) }
	fl := d[2]
	s := State{Counter: d[3], InCab: fl&1 != 0, Test: fl&2 != 0, Typing: fl&16 != 0, Takes: fl&32 != 0, Taken: d[38], Answer: d[39]}
	for i := 40; i < 46; i += 3 {
		if s.Takes && d[i+2] != 0 {
			s.Shown = append(s.Shown, Shown{binary.LittleEndian.Uint16(d[i:]), d[i+2] >> 5, d[i+2] & 31})
		}
	}
	lamps := binary.LittleEndian.Uint64(d[24:])
	known := func(b byte) float64 {
		if b == 255 {
			return 0
		}
		return float64(b)
	}
	s.V = map[string]float64{
		"speed": u16(4) / 10, "limit": float64(d[6]), "nextLimit": known(d[7]), "arsCode": known(d[8]),
		"kv": float64(int8(d[9])), "rev": float64(int8(d[10])), "valve": float64(d[11]),
		"nm": u16(12) / 100, "tm": u16(14) / 100, "tc": u16(16) / 100,
		"current": float64(int16(binary.LittleEndian.Uint16(d[18:]))), "hv": u16(20), "battery": float64(d[22]), "rk": float64(d[23]),
		"doorsL": float64(bits.OnesCount16(binary.LittleEndian.Uint16(d[32:]))),
		"doorsR": float64(bits.OnesCount16(binary.LittleEndian.Uint16(d[34:]))),
		"w18":    float64(d[37]), "inCab": b2f(s.InCab), "limitKnown": b2f(fl&4 != 0),
	}
	for _, x := range defs {
		if x.Kind == "bool" && x.bit >= 0 {
			s.V[x.ID] = b2f(lamps>>x.bit&1 != 0)
		}
	}
	return s
}

// demoData is the test pattern of the game: needles up and down in 20 s, lamps one after another.
func demoData(t time.Duration, counter byte) []byte {
	sec := t.Seconds()
	k := 1 - math.Abs(math.Mod(sec, 20)/10-1)
	d := make([]byte, stripBytes)
	put := func(i int, v float64) { binary.LittleEndian.PutUint16(d[i:], uint16(int(math.Round(v)))) }
	d[0], d[1], d[2], d[3], d[7], d[8] = 'M', version, 1|2|4|32, counter, 255, 255
	put(4, k*1000)
	d[6] = 60
	d[9] = byte(int8(int(sec)%7 - 3))
	d[10] = byte(int8(int(sec/7)%3 - 1))
	d[11] = byte(int(sec)%5 + 1)
	put(12, k*1000)
	put(14, k*600)
	put(16, k*400)
	put(18, k*1000-500)
	put(20, k*1000)
	d[22], d[23] = byte(k*100), byte(k*18)
	n := int(sec * 2)
	binary.LittleEndian.PutUint64(d[24:], 1<<(n%27)|1<<(32+n%17))
	for i, id := range [...]string{"VUD1Toggle", "KDLSet"} { // two controls: a switch that flips every five seconds and a still button
		binary.LittleEndian.PutUint16(d[40+i*3:], hashOf(id))
		d[42+i*3] = [...]byte{2<<5 | byte(int(sec/5)%2), 1 << 5}[i]
	}
	binary.LittleEndian.PutUint16(d[46:], crc16(d[:46]))
	return d
}
