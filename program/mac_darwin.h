#include <stdbool.h>
#include <stdint.h>
void mac_begin(void);   // on the first thread, before anything else
bool cap_allowed(void);
void cap_ask(void);
char *app_list(void);     // running Roblox programs with a window, a line each: pid, 1 for Studio, start in unix seconds, title (tabs between; free it)
int cap_open(int pid);    // the largest window of this program; 0 ok, 1 no window, 2 no permission, 3 other
const char *cap_error(void);
// copies x, y, w, h (w = 0: all) of the newest frame into *out (malloc), returns 0 when there is none newer than *seq, -1 when the stream died
int cap_grab(int x, int y, int w, int h, uint64_t *seq, void **out, int *ow, int *oh);
void cap_close(void);
int front_pid(void);
bool keys_allowed(void);
void keys_ask(void);
int key_send(uint16_t code, bool down);
void window_run(const char *url);
