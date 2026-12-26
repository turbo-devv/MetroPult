// MetroPult: the common part of both sketches. Lines between the program and the board (docs/PROTOCOL.md), contacts with
// debounce, a TM1637 four digit display. The file is the same in both folders.
#pragma once
#include <Arduino.h>

#define MP_GAUGES 8
#define MP_BLANK 32767

struct MpData {
  int gauge[MP_GAUGES];   // 0-1000
  uint32_t lamps;         // bit 0 = lamp 1
  int number;             // MP_BLANK = dark
};

// Reads the lines of the program. feed() returns 'P' when new data came, 'Q' when the program asks for the name.
class MpReader {
 public:
  MpData data;
  MpReader() { clear(); }
  void clear() {
    for (byte i = 0; i < MP_GAUGES; i++) data.gauge[i] = 0;
    data.lamps = 0;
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

// Contacts between a pin and GND. step() returns true when some contact changed; state: bit 0 = contact 0, 1 = closed.
template <byte COUNT>
class MpContacts {
 public:
  uint32_t state = 0;
  void begin(const byte *pins) {
    p = pins;
    for (byte i = 0; i < COUNT; i++) { pinMode(p[i], INPUT_PULLUP); since[i] = 0; }
  }
  bool step(unsigned long now) {
    bool changed = false;
    for (byte i = 0; i < COUNT; i++) {
      bool closed = digitalRead(p[i]) == LOW;
      if (closed == (bool)(state >> i & 1)) { since[i] = now; continue; }
      if (now - since[i] >= 15) {
        state ^= (uint32_t)1 << i;
        since[i] = now;
        changed = true;
      }
    }
    return changed;
  }
  void report(char *out) {
    static const char H[] = "0123456789ABCDEF";
    char body[12] = "S,";
    for (byte i = 0; i < 8; i++) body[2 + i] = H[state >> (28 - 4 * i) & 15];
    body[10] = 0;
    mpSeal(out, body);
  }

 private:
  const byte *p = NULL;
  unsigned long since[COUNT];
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
