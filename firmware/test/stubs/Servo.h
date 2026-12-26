#pragma once
#include <Arduino.h>
struct Servo { int pin = 0; void attach(int p) { pin = p; } void writeMicroseconds(int v) { analogLevel[pin] = v; } };
