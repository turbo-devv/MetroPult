// MetroPult для ESP32, ESP32-S2, ESP32-S3, ESP32-C3. Связь по USB (115200) или Wi-Fi (UDP, порт 4210).
// Правьте только таблицы ниже. Порядок стрелок, ламп и контактов тот же, что в программе MetroPult.
#include <ESPmDNS.h>
#include <WiFi.h>
#include <WiFiUdp.h>
#include "metropult.h"

// Wi-Fi: впишите свою сеть 2,4 ГГц. Пустое имя: только USB. В программе адрес платы: metropult.local
const char *WIFI_NAME = "";
const char *WIFI_PASSWORD = "";
const uint16_t UDP_PORT = 4210;

// Клавиши прямо с платы (USB HID). Только ESP32-S2 и ESP32-S3, в Arduino IDE: USB Mode = USB-OTG (TinyUSB). 1: включить.
// Тогда в программе MetroPult выключите "Нажимать клавиши".
#define HID_KEYS 0

// Стрелки: тип и вывод. SERVO: сервопривод, METER: вольтметр или миллиамперметр через резистор, NONE: нет.
// lo и hi: крайние положения, для SERVO в микросекундах импульса, для METER от 0 до 4095.
enum { NONE, SERVO, METER };
struct GaugePin { byte type, pin; int lo, hi; };
const GaugePin GAUGES[MP_GAUGES] = {
  {SERVO, 13, 600, 2400},   // 1: скорость
  {SERVO, 14, 600, 2400},   // 2: напорная магистраль
  {SERVO, 27, 600, 2400},   // 3: тормозная магистраль
  {SERVO, 26, 600, 2400},   // 4: тормозные цилиндры
  {METER, 25, 0, 4095},       // 5: ток
  {NONE, 0, 0, 0}, {NONE, 0, 0, 0}, {NONE, 0, 0, 0},
};

// Лампы 1, 2, 3...: светодиод через резистор 220-470 Ом на GND. Мощные лампы только через транзистор.
const byte LAMPS[] = {4, 5, 18, 19, 23};

// Контакты 0, 1, 2...: между выводом и GND, внешний резистор не нужен. Выводы 34-39 обычной ESP32 не подходят.
const byte CONTACTS[] = {15, 16, 17, 32, 33};

// Матрица, если выводов не хватает: ряды и столбцы. 8 рядов и 8 столбцов это 64 контакта на 16 выводах.
// У каждого контакта матрицы свой диод 1N4148, полоской к ряду. Номера матрицы идут после обычных контактов.
const byte MATRIX_ROWS[] = {};
const byte MATRIX_COLS[] = {};

// Цифровой указатель TM1637: выводы CLK и DIO, -1: нет.
const int DISPLAY_CLK = 21, DISPLAY_DIO = 22;

const byte N_LAMPS = sizeof(LAMPS), N_CONTACTS = sizeof(CONTACTS) + sizeof(MATRIX_ROWS) * sizeof(MATRIX_COLS);

#if HID_KEYS
#include <USB.h>
#include <USBHIDKeyboard.h>
USBHIDKeyboard Keyboard;
// Клавиша каждого контакта. hold: держать, пока контакт замкнут, иначе одно короткое нажатие. 0: контакт без клавиши.
struct KeyOf { uint8_t key; bool hold; };
const KeyOf KEYS[N_CONTACTS] = {{'4', false}, {'1', false}, {'2', false}, {' ', true}, {'l', true}};
#endif

MpReader usb, net;
MpContacts<sizeof(CONTACTS), sizeof(MATRIX_ROWS), sizeof(MATRIX_COLS)> contacts;
MpDisplay display;
WiFiUDP udp;
IPAddress peer;
uint16_t peerPort = 0;
unsigned long lastData = 0, lastReport = 0;
bool dark = true, online = false;

// the PWM calls differ between the versions 2 and 3 of the ESP32 core
void pwmBegin(byte i, byte pin, int hz, int bits) {
#if ESP_ARDUINO_VERSION_MAJOR >= 3
  ledcAttach(pin, hz, bits);
#else
  ledcSetup(i, hz, bits);
  ledcAttachPin(pin, i);
#endif
}
void pwmWrite(byte i, byte pin, uint32_t duty) {
#if ESP_ARDUINO_VERSION_MAJOR >= 3
  ledcWrite(pin, duty);
#else
  ledcWrite(i, duty);
#endif
}

void show(const MpData &d) {
  for (byte i = 0; i < MP_GAUGES; i++) {
    const GaugePin &g = GAUGES[i];
    long v = map(d.gauge[i], 0, 1000, g.lo, g.hi);
    if (g.type == SERVO) pwmWrite(i, g.pin, (uint32_t)v * 16384UL / 20000UL);   // 50 Hz: a period of 20000 us
    if (g.type == METER) pwmWrite(i, g.pin, v);
  }
  for (byte i = 0; i < N_LAMPS; i++) digitalWrite(LAMPS[i], MP_LAMP(d, i) ? HIGH : LOW);
  display.show(d.number);
}

void setup() {
  Serial.begin(115200);
  // on the ESP32 before core 3 two neighbouring channels share a timer: all gauges of a pair must then be of one type
  for (byte i = 0; i < MP_GAUGES; i++) {
    if (GAUGES[i].type == SERVO) pwmBegin(i, GAUGES[i].pin, 50, 14);
    if (GAUGES[i].type == METER) pwmBegin(i, GAUGES[i].pin, 5000, 12);
  }
  for (byte i = 0; i < N_LAMPS; i++) pinMode(LAMPS[i], OUTPUT);
  contacts.begin(CONTACTS, MATRIX_ROWS, MATRIX_COLS);
  display.begin(DISPLAY_CLK, DISPLAY_DIO);
#if HID_KEYS
  Keyboard.begin();
  USB.begin();
#endif
  if (WIFI_NAME[0]) {
    WiFi.mode(WIFI_STA);
    WiFi.setSleep(false);   // else the data comes in bursts
    WiFi.begin(WIFI_NAME, WIFI_PASSWORD);
  }
  show(usb.data);
}

void sendUdp(const char *s) {
  if (!online || !peerPort) return;
  udp.beginPacket(peer, peerPort);
  udp.print(s);
  udp.endPacket();
}

void take(MpReader &r, char what, unsigned long now, bool fromNet) {
  if (what == 'P') {
    lastData = now;
    dark = false;
    show(r.data);
  } else if (what == 'Q') {
    char out[24];
    mpSeal(out, "H,1,ESP32");
    if (fromNet) sendUdp(out); else Serial.print(out);
  }
}

void loop() {
  unsigned long now = millis();
  if (WIFI_NAME[0] && (WiFi.status() == WL_CONNECTED) != online) {
    online = !online;
    if (online) {
      udp.begin(UDP_PORT);
      MDNS.begin("metropult");
      Serial.println(WiFi.localIP());
    } else {
      udp.stop();
      MDNS.end();
      peerPort = 0;
    }
  }
  while (Serial.available()) take(usb, usb.feed(Serial.read()), now, false);
  while (online && udp.parsePacket() > 0) {
    IPAddress from = udp.remoteIP();
    uint16_t port = udp.remotePort();
    while (udp.available()) {
      char what = net.feed(udp.read());
      if (what) {   // only who sends right lines gets the answers
        peer = from;
        peerPort = port;
      }
      take(net, what, now, true);
    }
  }
  if (!dark && now - lastData > 1000) {   // программа молчит: всё гаснет
    dark = true;
    usb.clear();
    show(usb.data);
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
    char out[MP_LINE];
    contacts.report(out);
    Serial.print(out);
    sendUdp(out);
  }
#endif
}
