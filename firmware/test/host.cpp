// Runs a sketch on this computer: host <serial device>. Prints the levels of its pins on every change, a line "press N"
// or "release N" on the standard input closes and opens the contact on pin N.
#include SKETCH
int pinLevel[80], analogLevel[80];
SerialPort Serial;
#if HID_KEYS && !defined(ESP)
Keyboard_ Keyboard;
#endif
static bool closed[80];
int digitalRead(int p) { return closed[p] ? LOW : HIGH; }
int main(int argc, char **argv) {
  if (argc > 1) Serial.fd = open(argv[1], O_RDWR | O_NOCTTY);
  setup();
  char was[600] = "";
  for (;;) {
    loop();
    pollfd p = {0, POLLIN, 0};
    char b[64];
    if (poll(&p, 1, 1) > 0) {
      if (!fgets(b, sizeof b, stdin)) return 0;
      char w[16]; int n;
      if (sscanf(b, "%15s %d", w, &n) == 2 && n >= 0 && n < 80) closed[n] = w[0] == 'p';
    }
    char s[600]; int k = sprintf(s, "G");
    for (auto &g : GAUGES) k += sprintf(s + k, " %d", g.type ? analogLevel[g.pin] : -1);
    k += sprintf(s + k, " L ");
    for (byte l : LAMPS) k += sprintf(s + k, "%d", pinLevel[l] != 0);
    if (strcmp(s, was)) { puts(s); fflush(stdout); strcpy(was, s); }
  }
}
