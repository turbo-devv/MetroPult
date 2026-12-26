// MetroPult для Arduino Uno, Nano, Mega, Leonardo, Micro. Связь по USB, 115200.
// Правьте только таблицы ниже. Порядок стрелок, ламп и контактов тот же, что в программе MetroPult.
#include <Servo.h>
#include "metropult.h"

// Клавиши прямо с платы (USB HID). Работает только на Leonardo и Micro. 1: включить.
// Тогда в программе MetroPult выключите "Нажимать клавиши".
#define HID_KEYS 0

// Стрелки: тип и вывод. SERVO: сервопривод, PWM: вольтметр или миллиамперметр через резистор, NONE: нет.
// lo и hi: крайние положения, для SERVO в микросекундах импульса, для PWM от 0 до 255.
enum { NONE, SERVO, PWM };
struct GaugePin { byte type, pin; int lo, hi; };
const GaugePin GAUGES[MP_GAUGES] = {
  {SERVO, 9, 600, 2400},    // 1: скорость
  {SERVO, 10, 600, 2400},   // 2: напорная магистраль
  {PWM, 5, 0, 255},         // 3: тормозная магистраль
  {PWM, 6, 0, 255},         // 4: тормозные цилиндры
  {NONE, 0, 0, 0}, {NONE, 0, 0, 0}, {NONE, 0, 0, 0}, {NONE, 0, 0, 0},
};

// Лампы 1, 2, 3...: светодиод через резистор 220-470 Ом на GND. Мощные лампы только через транзистор.
const byte LAMPS[] = {2, 3, 4, 7, 8};

// Контакты 0, 1, 2...: между выводом и GND, внешний резистор не нужен.
const byte CONTACTS[] = {A0, A1, A2, A3, A4, A5};

// Цифровой указатель TM1637: выводы CLK и DIO, -1: нет.
const int DISPLAY_CLK = 11, DISPLAY_DIO = 12;

const byte N_LAMPS = sizeof(LAMPS), N_CONTACTS = sizeof(CONTACTS);

#if HID_KEYS
#include <Keyboard.h>
// Клавиша каждого контакта. hold: держать, пока контакт замкнут, иначе одно короткое нажатие.
struct KeyOf { uint8_t key; bool hold; };
const KeyOf KEYS[N_CONTACTS] = {{'4', false}, {'1', false}, {'2', false}, {'3', false}, {' ', true}, {'l', true}};
#endif

MpReader reader;
MpContacts<N_CONTACTS> contacts;
MpDisplay display;
Servo servos[MP_GAUGES];
unsigned long lastData = 0, lastReport = 0;
bool dark = true;

void show(const MpData &d) {
  for (byte i = 0; i < MP_GAUGES; i++) {
    const GaugePin &g = GAUGES[i];
    int v = map(d.gauge[i], 0, 1000, g.lo, g.hi);
    if (g.type == SERVO) servos[i].writeMicroseconds(v);
    if (g.type == PWM) analogWrite(g.pin, v);
  }
  for (byte i = 0; i < N_LAMPS; i++) digitalWrite(LAMPS[i], d.lamps >> i & 1);
  display.show(d.number);
}

void setup() {
  Serial.begin(115200);
  for (byte i = 0; i < MP_GAUGES; i++) {
    if (GAUGES[i].type == SERVO) servos[i].attach(GAUGES[i].pin);
    if (GAUGES[i].type == PWM) pinMode(GAUGES[i].pin, OUTPUT);
  }
  for (byte i = 0; i < N_LAMPS; i++) pinMode(LAMPS[i], OUTPUT);
  contacts.begin(CONTACTS);
  display.begin(DISPLAY_CLK, DISPLAY_DIO);
#if HID_KEYS
  Keyboard.begin();
#endif
  show(reader.data);
}

void loop() {
  unsigned long now = millis();
  char out[24];
  while (Serial.available()) {
    char what = reader.feed(Serial.read());
    if (what == 'P') {
      lastData = now;
      dark = false;
      show(reader.data);
    } else if (what == 'Q') {
      mpSeal(out, "H,1,Arduino");
      Serial.print(out);
    }
  }
  if (!dark && now - lastData > 1000) {   // программа молчит: всё гаснет
    dark = true;
    reader.clear();
    show(reader.data);
  }
#if HID_KEYS
  uint32_t was = contacts.state;
  if (contacts.step(now)) {
    for (byte i = 0; i < N_CONTACTS; i++) {
      if (((was ^ contacts.state) >> i & 1) == 0) continue;
      bool closed = contacts.state >> i & 1;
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
    Serial.print(out);
  }
#endif
}
