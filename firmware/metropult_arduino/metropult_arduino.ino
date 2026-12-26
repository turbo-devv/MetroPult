// MetroPult для Arduino Uno, Nano, Mega, Due, Leonardo, Micro. Связь по USB, 115200.
// Правьте только таблицы ниже. Порядок стрелок, ламп и контактов тот же, что в программе MetroPult.
#include <Servo.h>
#include "metropult.h"

// Клавиши прямо с платы (USB HID). Работает на Leonardo, Micro и Due (на Due через разъём Native USB). 1: включить.
// Тогда в программе MetroPult выключите "Управлять кабиной с пульта".
#define HID_KEYS 0

// Порт связи с программой. На Due: Serial это разъём Programming, SerialUSB это разъём Native.
#define LINK Serial

// Стрелки: тип и вывод. SERVO: сервопривод, METER: вольтметр или миллиамперметр через резистор, NONE: нет.
// lo и hi: крайние положения, для SERVO в микросекундах импульса, для METER от 0 до 255.
// Лампы 1, 2, 3...: светодиод через резистор на GND. Мощные лампы только через транзистор.
// Контакты 0, 1, 2...: между выводом и GND, внешний резистор не нужен.
// Цифровой указатель TM1637: выводы CLK и DIO, -1: нет.
enum { NONE, SERVO, METER };
struct GaugePin { byte type, pin; int lo, hi; };

#if defined(ARDUINO_ARCH_SAM) || defined(__AVR_ATmega2560__)
// ---------------------------------------------------------------- Due и Mega
// Due работает от 3,3 В: 5 В на любой вывод её сожжёт. Светодиоды на Due через 1 кОм: выводы слабее, чем у Mega.
const GaugePin GAUGES[MP_GAUGES] = {
  {SERVO, 2, 600, 2400},    // 1: скорость
  {SERVO, 3, 600, 2400},    // 2: напорная магистраль
  {SERVO, 4, 600, 2400},    // 3: тормозная магистраль
  {SERVO, 5, 600, 2400},    // 4: тормозные цилиндры
  {METER, 6, 0, 255},         // 5: ток двигателей
  {METER, 7, 0, 255},         // 6: контактный рельс
  {METER, 8, 0, 255},         // 7: батарея
  {METER, 9, 0, 255},         // 8
};
const byte LAMPS[] = {22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41};
const byte CONTACTS[] = {A0, A1, A2, A3, A4, A5, A6, A7, A8, A9, A10, A11, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53};
const int DISPLAY_CLK = 11, DISPLAY_DIO = 12;
#else
// ---------------------------------------------------------------- Uno, Nano, Leonardo, Micro
const GaugePin GAUGES[MP_GAUGES] = {
  {SERVO, 9, 600, 2400},    // 1: скорость
  {SERVO, 10, 600, 2400},   // 2: напорная магистраль
  {METER, 5, 0, 255},         // 3: тормозная магистраль
  {METER, 6, 0, 255},         // 4: тормозные цилиндры
  {NONE, 0, 0, 0}, {NONE, 0, 0, 0}, {NONE, 0, 0, 0}, {NONE, 0, 0, 0},
};
const byte LAMPS[] = {2, 3, 4, 7, 8};
const byte CONTACTS[] = {A0, A1, A2, A3, A4, A5};
const int DISPLAY_CLK = 11, DISPLAY_DIO = 12;
#endif

// Матрица, если выводов не хватает: ряды и столбцы. 8 рядов и 8 столбцов это 64 контакта на 16 выводах.
// У каждого контакта матрицы свой диод 1N4148, полоской к ряду. Номера матрицы идут после обычных контактов.
const byte MATRIX_ROWS[] = {};
const byte MATRIX_COLS[] = {};

const byte N_LAMPS = sizeof(LAMPS), N_CONTACTS = sizeof(CONTACTS) + sizeof(MATRIX_ROWS) * sizeof(MATRIX_COLS);

#if HID_KEYS
#include <Keyboard.h>
// Клавиша каждого контакта. hold: держать, пока контакт замкнут, иначе одно короткое нажатие. 0: контакт без клавиши.
struct KeyOf { uint8_t key; bool hold; };
const KeyOf KEYS[N_CONTACTS] = {{'4', false}, {'1', false}, {'2', false}, {'3', false}, {' ', true}, {'l', true}};
#endif

MpReader reader;
MpContacts<sizeof(CONTACTS), sizeof(MATRIX_ROWS), sizeof(MATRIX_COLS)> contacts;
MpDisplay display;
Servo servos[MP_GAUGES];
#if defined(ARDUINO_ARCH_SAM)
#define BOARD "H,1,Arduino Due"
#else
#define BOARD "H,1,Arduino"
#endif
unsigned long lastData = 0, lastReport = 0;
bool dark = true;

void show(const MpData &d) {
  for (byte i = 0; i < MP_GAUGES; i++) {
    const GaugePin &g = GAUGES[i];
    int v = map(d.gauge[i], 0, 1000, g.lo, g.hi);
    if (g.type == SERVO) servos[i].writeMicroseconds(v);
    if (g.type == METER) analogWrite(g.pin, v);
  }
  for (byte i = 0; i < N_LAMPS; i++) digitalWrite(LAMPS[i], MP_LAMP(d, i) ? HIGH : LOW);
  display.show(d.number);
}

void setup() {
  LINK.begin(115200);
  for (byte i = 0; i < MP_GAUGES; i++) {
    if (GAUGES[i].type == SERVO) servos[i].attach(GAUGES[i].pin);
    if (GAUGES[i].type == METER) pinMode(GAUGES[i].pin, OUTPUT);
  }
  for (byte i = 0; i < N_LAMPS; i++) pinMode(LAMPS[i], OUTPUT);
  contacts.begin(CONTACTS, MATRIX_ROWS, MATRIX_COLS);
  display.begin(DISPLAY_CLK, DISPLAY_DIO);
#if HID_KEYS
  Keyboard.begin();
#endif
  show(reader.data);
}

void loop() {
  unsigned long now = millis();
  char out[MP_LINE];
  while (LINK.available()) {
    char what = reader.feed(LINK.read());
    if (what == 'P') {
      lastData = now;
      dark = false;
      show(reader.data);
    } else if (what == 'Q') {
      mpSeal(out, BOARD);
      LINK.print(out);
    }
  }
  if (!dark && now - lastData > 1000) {   // программа молчит: всё гаснет
    dark = true;
    reader.clear();
    show(reader.data);
  }
#if HID_KEYS
  static bool was[N_CONTACTS + 1];
  if (contacts.step(now)) {
    for (byte i = 0; i < N_CONTACTS; i++) {
      bool closed = contacts.closed(i);
      if (closed == was[i] || !KEYS[i].key) continue;
      was[i] = closed;
      if (KEYS[i].hold) {
        if (closed) Keyboard.press(KEYS[i].key); else Keyboard.release(KEYS[i].key);
      } else if (closed) {
        Keyboard.press(KEYS[i].key);
        delay(60);
        Keyboard.release(KEYS[i].key);
      }
    }
  }
#else
  if (contacts.step(now) || now - lastReport >= 250) {
    lastReport = now;
    contacts.report(out);
    LINK.print(out);
  }
#endif
}
