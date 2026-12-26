package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Input says what one contact of the desk does.
// With a control of the cab (ID): "follow" (closed = on or pressed, open = off or let go), "inverse" (the other way round),
// "flip" (every closing flips it), "pos" (closing puts it to position To), "up" and "down" (closing turns it by one).
// With a key: "hold" (key down while closed), "tap" (one press on closing), "change" (one press on every change).
type Input struct {
	N      int    `json:"n"`
	Action string `json:"action"`
	Key    string `json:"key"`
	To     int    `json:"to"`
	ID     string `json:"id,omitempty"`
}

type Profile struct {
	Name     string   `json:"name"`
	Rate     int      `json:"rate"` // lines per second to the board
	Gauges   []Gauge  `json:"gauges"`
	Lamps    []string `json:"lamps"`
	Digits   string   `json:"digits"`
	SerialOn bool     `json:"serialOn"`
	Port     string   `json:"port"`
	Baud     int      `json:"baud"`
	UDPOn    bool     `json:"udpOn"`
	Host     string   `json:"host"`
	UDPPort  int      `json:"udpPort"`
	KeysOn   bool     `json:"keysOn"`
	Inputs   []Input  `json:"inputs"`
	Train    string   `json:"train"` // whose controls the window lists while the player is not in a cab
}

func defaultProfile() Profile {
	p := Profile{
		Name: "81-717", Rate: 20, Digits: "speed", Baud: 115200, UDPPort: 4210, Host: "metropult.local",
		Gauges: []Gauge{
			{"speed", 0, 100, 0, 1000}, {"nm", 0, 16, 0, 1000}, {"tm", 0, 16, 0, 1000}, {"tc", 0, 6, 0, 1000},
			{"current", -500, 500, 0, 1000}, {"hv", 0, 1000, 0, 1000}, {"battery", 0, 150, 0, 1000}, {"", 0, 100, 0, 1000},
		},
		Lamps: []string{
			"ARS_OCh", "ARS_0", "ARS_40", "ARS_60", "ARS_70", "ARS_80", "L_LSD", "L_RP",
			"L_LSN", "GreenRPLight", "L_LhRK", "L_LKT", "L_LKVD", "L_LST", "L_LVD", "L_LN", "L_LRS", "PneumoLight", "ring",
		},
		Train: "81-717",
		Inputs: []Input{
			{N: 0, Action: "pos", ID: "KV", To: 3}, {N: 1, Action: "pos", ID: "KV", To: 4}, {N: 2, Action: "pos", ID: "KV", To: 5}, {N: 3, Action: "pos", ID: "KV", To: 6},
			{N: 4, Action: "pos", ID: "KV", To: 2}, {N: 5, Action: "pos", ID: "KV", To: 1}, {N: 6, Action: "pos", ID: "KV", To: 0},
			{N: 7, Action: "pos", ID: "REV", To: 2}, {N: 8, Action: "pos", ID: "REV", To: 1}, {N: 9, Action: "pos", ID: "REV", To: 0},
			{N: 10, Action: "follow", ID: "KVTSet"}, {N: 11, Action: "hold", Key: "L"}, {N: 12, Action: "follow", ID: "KDLSet"}, {N: 13, Action: "follow", ID: "KDPSet"},
			{N: 14, Action: "follow", ID: "VUD1Toggle"}, {N: 15, Action: "follow", ID: "VozvratRPSet"},
		},
	}
	p.normalize()
	return p
}

func (p *Profile) normalize() {
	for len(p.Gauges) < nGauges {
		p.Gauges = append(p.Gauges, Gauge{Max: 100, Hi: 1000})
	}
	p.Gauges = p.Gauges[:nGauges]
	for len(p.Lamps) < nLamps {
		p.Lamps = append(p.Lamps, "")
	}
	p.Lamps = p.Lamps[:nLamps]
	if p.Rate < 1 || p.Rate > 50 {
		p.Rate = 20
	}
	if p.Baud <= 0 {
		p.Baud = 115200
	}
	if p.UDPPort <= 0 || p.UDPPort > 65535 {
		p.UDPPort = 4210
	}
	if p.Inputs == nil {
		p.Inputs = []Input{}
	}
	if p.Train == "" {
		p.Train = "81-717"
	}
	for i := range p.Inputs { // the reverser of version 1.0
		if in := &p.Inputs[i]; in.Action == "rev" {
			*in = Input{N: in.N, Action: "pos", ID: "REV", To: in.To + 1}
		}
	}
}

// Store keeps the profiles as JSON files in the settings folder of the user.
type Store struct{ dir string }

func openStore() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	if d := os.Getenv("METROPULT_DIR"); d != "" {
		base = d
	}
	dir := filepath.Join(base, "MetroPult", "profiles")
	return &Store{dir}, os.MkdirAll(dir, 0o755)
}

var badName = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]`)

func (s *Store) file(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || strings.HasPrefix(name, ".") || badName.MatchString(name) {
		return "", errors.New("недопустимое имя профиля")
	}
	return filepath.Join(s.dir, name+".json"), nil
}

func (s *Store) list() []string {
	out := []string{}
	files, _ := filepath.Glob(filepath.Join(s.dir, "*.json"))
	for _, f := range files {
		out = append(out, strings.TrimSuffix(filepath.Base(f), ".json"))
	}
	sort.Strings(out)
	return out
}

func (s *Store) load(name string) (Profile, error) {
	var p Profile
	f, err := s.file(name)
	if err != nil {
		return p, err
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(b, &p); err != nil {
		return p, err
	}
	p.Name = name
	p.normalize()
	return p, nil
}

func (s *Store) save(p Profile) error {
	f, err := s.file(p.Name)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	if err = os.WriteFile(f+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(f+".tmp", f)
}

func (s *Store) remove(name string) error {
	f, err := s.file(name)
	if err != nil {
		return err
	}
	return os.Remove(f)
}

func (s *Store) last() string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(s.dir), "last.txt"))
	return strings.TrimSpace(string(b))
}

func (s *Store) setLast(name string) {
	os.WriteFile(filepath.Join(filepath.Dir(s.dir), "last.txt"), []byte(name), 0o644)
}
