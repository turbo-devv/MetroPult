#pragma once
#include <Arduino.h>
struct Keyboard_ { void begin() {} void press(uint8_t) {} void release(uint8_t) {} };
extern Keyboard_ Keyboard;
