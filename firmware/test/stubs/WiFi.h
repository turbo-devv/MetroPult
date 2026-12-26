#pragma once
#include <Arduino.h>
#ifndef ESP_ARDUINO_VERSION_MAJOR
#define ESP_ARDUINO_VERSION_MAJOR 3
#endif
enum { WIFI_STA, WL_CONNECTED };
struct IPAddress { sockaddr_in a = {}; };
struct WiFiClass { void mode(int) {} void setSleep(bool) {} void begin(const char *, const char *) {} int status() { return WL_CONNECTED; } IPAddress localIP() { return {}; } };
static WiFiClass WiFi;
inline void ledcAttach(int, int, int) {}
inline void ledcSetup(int, int, int) {}
inline void ledcAttachPin(int, int) {}
inline void ledcWrite(int p, int v) { analogLevel[p] = v; }
