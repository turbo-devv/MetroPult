#pragma once
#include <WiFi.h>
struct WiFiUDP {
  int fd = -1, n = 0, at = 0;
  char b[1500];
  sockaddr_in from = {}, to = {};
  void begin(int port) {
    fd = socket(AF_INET, SOCK_DGRAM, 0);
    sockaddr_in a = {};
    a.sin_family = AF_INET;
    a.sin_port = htons(getenv("MP_UDP") ? atoi(getenv("MP_UDP")) : port);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (bind(fd, (sockaddr *)&a, sizeof a)) perror("bind");
    fcntl(fd, F_SETFL, O_NONBLOCK);
  }
  void stop() { close(fd); }
  int parsePacket() { socklen_t l = sizeof from; n = recvfrom(fd, b, sizeof b, 0, (sockaddr *)&from, &l); at = 0; return n; }
  IPAddress remoteIP() { return {from}; }
  uint16_t remotePort() { return ntohs(from.sin_port); }
  int available() { return n - at; }
  int read() { return b[at++]; }
  void beginPacket(IPAddress ip, uint16_t) { to = ip.a; }
  void print(const char *s) { sendto(fd, s, strlen(s), 0, (sockaddr *)&to, sizeof to); }
  void endPacket() {}
};
