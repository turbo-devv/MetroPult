// Stand-ins of the Arduino calls: the sketch is compiled for this computer and talks over a pseudo terminal or UDP.
// It proves the syntax and the logic, not the build for the chip.
#pragma once
#include <arpa/inet.h>
#include <fcntl.h>
#include <poll.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>
typedef uint8_t byte;
enum { LOW, HIGH };
enum { INPUT, OUTPUT, INPUT_PULLUP };
enum { A0 = 54, A1, A2, A3, A4, A5, A6, A7, A8, A9, A10, A11 };
#define constrain(x, a, b) ((x) < (a) ? (a) : (x) > (b) ? (b) : (x))
extern int pinLevel[80], analogLevel[80], pinModes[80];
inline unsigned long millis() { timespec t; clock_gettime(CLOCK_MONOTONIC, &t); return t.tv_sec * 1000UL + t.tv_nsec / 1000000; }
inline void delay(int ms) { usleep(ms * 1000); }
inline void delayMicroseconds(int) {}
inline void pinMode(int p, int m) { pinModes[p] = m; }
inline void digitalWrite(int p, int v) { pinLevel[p] = v; }
inline void analogWrite(int p, int v) { analogLevel[p] = v; }
int digitalRead(int p);
inline long map(long x, long a, long b, long c, long d) { return (x - a) * (d - c) / (b - a) + c; }
struct SerialPort {
  int fd = -1;
  void begin(long) {}
  int available() { pollfd p = {fd, POLLIN, 0}; return fd >= 0 && poll(&p, 1, 0) > 0 && (p.revents & POLLIN); }
  int read() { char c = 0; return ::read(fd, &c, 1) == 1 ? c : 0; }
  void print(const char *s) { if (fd >= 0) (void)!write(fd, s, strlen(s)); }
  template <class T> void println(T) {}
};
extern SerialPort Serial;
