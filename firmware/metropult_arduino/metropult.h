// MetroPult: the common part of both sketches. Lines between the program and the board (docs/PROTOCOL.md), contacts with
// debounce, a TM1637 four digit display. The file is the same in both folders.
#pragma once
#include <Arduino.h>

#define MP_GAUGES 8
#define MP_BLANK 32767
#define MP_LINE 44   // the longest line of the board

#define MP_LAMP(d, i) ((i) < 32 ? (d).lamps >> (i) & 1 : (d).lamps2 >> ((i) - 32) & 1)

struct MpData {
  int gauge[MP_GAUGES];   // 0-1000
  uint32_t lamps;         // bit 0 = lamp 1
  uint32_t lamps2;        // lamps 33-64
  int number;             // MP_BLANK = dark
};

// Reads the lines of the program. feed() returns 'P' when new data came, 'Q' when the program asks for the name.
class MpReader {
 public:
  MpData data;
  MpReader() { clear(); }
  void clear() {
    for (byte i = 0; i < MP_GAUGES; i++) data.gauge[i] = 0;
    data.lamps = data.lamps2 = 0;
    data.number = MP_BLANK;
  }
  char feed(char c) {
    if (c == '$') { n = 0; on = true; return 0; }
    if (!on) return 0;
    if (c == '\n' || c == '\r') { on = false; buf[n] = 0; return line(); }
    if (n >= sizeof(buf) - 1) { on = false; return 0; }
    buf[n++] = c;
    return 0;
  }

 private:
  char buf[100];
  byte n = 0;
  bool on = false;
  static int hex(char c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
  }
  char line() {
    if (n < 4 || buf[n - 3] != '*') return 0;
    int a = hex(buf[n - 2]), b = hex(buf[n - 1]);
    byte x = 0;
    for (byte i = 0; i < n - 3; i++) x ^= (byte)buf[i];
    if (a < 0 || b < 0 || x != (byte)(a * 16 + b)) return 0;
    buf[n - 3] = 0;
    if (buf[0] == 'Q') return 'Q';
    if (buf[0] != 'P' || buf[1] != ',') return 0;
    MpData d;
    char *p = strchr(buf + 2, ',');   // the number of the line is not needed
    for (byte i = 0; i < MP_GAUGES; i++) {
      if (!p) return 0;
      d.gauge[i] = constrain(atoi(p + 1), 0, 1000);
      p = strchr(p + 1, ',');
    }
    if (!p) return 0;
    d.lamps = strtoul(p + 1, NULL, 16);
    p = strchr(p + 1, ',');
    if (!p) return 0;
    d.number = atoi(p + 1);
    p = strchr(p + 1, ',');   // only when the profile has more than 32 lamps
    d.lamps2 = p ? strtoul(p + 1, NULL, 16) : 0;
    data = d;
    return 'P';
  }
};

// Writes "$body*XX\n" into out (at least strlen(body) + 6 bytes).
inline void mpSeal(char *out, const char *body) {
  static const char H[] = "0123456789ABCDEF";
  byte x = 0;
  char *o = out;
  *o++ = '$';
  for (const char *p = body; *p; p++) { x ^= (byte)*p; *o++ = *p; }
  *o++ = '*';
  *o++ = H[x >> 4];
  *o++ = H[x & 15];
  *o++ = '\n';
  *o = 0;
}

// Contacts: PINS of them between a pin and GND, then ROWS x COLS of a matrix (row by row), 128 at most. A closed contact of
// the matrix joins its row with its column, each through its own diode: anode to the column, cathode to the row.
// step() returns true when some contact changed.
template <byte PINS, byte ROWS, byte COLS>
class MpContacts {
 public:
  static const byte COUNT = PINS + ROWS * COLS;
  static_assert(PINS + ROWS * COLS <= 128, "128 contacts at most");
  void begin(const byte *pins, const byte *rowPins, const byte *colPins) {
    p = pins;
    r = rowPins;
    c = colPins;
    for (byte i = 0; i < PINS; i++) pinMode(p[i], INPUT_PULLUP);
    for (byte i = 0; i < ROWS; i++) pinMode(r[i], INPUT);
    for (byte i = 0; i < COLS; i++) pinMode(c[i], INPUT_PULLUP);
  }
  bool closed(byte i) const { return state[i >> 3] >> (i & 7) & 1; }
  bool step(unsigned long now) {
    bool changed = false;
    for (byte i = 0; i < PINS; i++) changed |= look(i, digitalRead(p[i]) == LOW, now);
    for (byte y = 0; y < ROWS; y++) {
      pinMode(r[y], OUTPUT);
      digitalWrite(r[y], LOW);
      delayMicroseconds(5);
      for (byte x = 0; x < COLS; x++) changed |= look(PINS + y * COLS + x, digitalRead(c[x]) == LOW, now);
      pinMode(r[y], INPUT);
    }
    return changed;
  }
  void report(char *out) {   // out: MP_LINE bytes
    static const char H[] = "0123456789ABCDEF";
    char body[MP_LINE - 5] = "S,";
    char *o = body + 2;
    for (byte i = sizeof(state); i--;) { *o++ = H[state[i] >> 4]; *o++ = H[state[i] & 15]; }
    *o = 0;
    mpSeal(out, body);
  }

 private:
  const byte *p = NULL, *r = NULL, *c = NULL;
  byte state[(COUNT + 7) / 8 + (COUNT == 0)] = {0};
  byte since[COUNT + (COUNT == 0)] = {0};   // the low byte of the time: enough for 15 ms
  bool look(byte i, bool now1, unsigned long now) {
    if (now1 == closed(i)) { since[i] = now; return false; }
    if ((byte)(now - since[i]) < 15) return false;
    state[i >> 3] ^= 1 << (i & 7);
    since[i] = now;
    return true;
  }
};

// Four digits on a TM1637, without a library.
class MpDisplay {
 public:
  void begin(int clkPin, int dioPin) {
    clk = clkPin;
    dio = dioPin;
    if (clk < 0) return;
    pinMode(clk, OUTPUT);
    pinMode(dio, OUTPUT);
    digitalWrite(clk, HIGH);
    digitalWrite(dio, HIGH);
    show(MP_BLANK);
  }
  void show(int v) {
    if (clk < 0 || v == last) return;
    last = v;
    static const byte SEG[] = {0x3F, 0x06, 0x5B, 0x4F, 0x66, 0x6D, 0x7D, 0x07, 0x7F, 0x6F};
    byte d[4] = {0, 0, 0, 0};
    if (v != MP_BLANK) {
      bool minus = v < 0;
      int x = constrain(minus ? -v : v, 0, minus ? 999 : 9999);
      int i = 3;
      do { d[i--] = SEG[x % 10]; x /= 10; } while (x && i >= 0);
      if (minus && i >= 0) d[i] = 0x40;
    }
    start(); put(0x40); stop();
    start(); put(0xC0);
    for (byte i = 0; i < 4; i++) put(d[i]);
    stop();
    start(); put(0x8A); stop();
  }

 private:
  int clk = -1, dio = -1, last = -32768;
  void pause() { delayMicroseconds(5); }
  void start() { digitalWrite(dio, HIGH); digitalWrite(clk, HIGH); pause(); digitalWrite(dio, LOW); pause(); digitalWrite(clk, LOW); }
  void stop() { digitalWrite(dio, LOW); pause(); digitalWrite(clk, HIGH); pause(); digitalWrite(dio, HIGH); pause(); }
  void put(byte b) {
    for (byte i = 0; i < 8; i++) {
      digitalWrite(clk, LOW);
      digitalWrite(dio, b >> i & 1);
      pause();
      digitalWrite(clk, HIGH);
      pause();
    }
    digitalWrite(clk, LOW);   // the answer of the chip is not read
    pinMode(dio, INPUT);
    pause();
    digitalWrite(clk, HIGH);
    pause();
    digitalWrite(clk, LOW);
    pinMode(dio, OUTPUT);
  }
};
