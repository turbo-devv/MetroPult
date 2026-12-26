package main

/*
#cgo CFLAGS: -mmacosx-version-min=14.0 -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -mmacosx-version-min=14.0 -framework AppKit -framework ApplicationServices -framework CoreMedia -framework CoreVideo -framework ScreenCaptureKit -framework WebKit
#include <stdlib.h>
#include "mac_darwin.h"
*/
import "C"

import (
	"errors"
	"image"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

type macCapture struct{ seq C.uint64_t }

func listSessions() []Session {
	c := C.app_list()
	defer C.free(unsafe.Pointer(c))
	out := []Session{}
	for _, l := range strings.Split(C.GoString(c), "\n") {
		f := strings.SplitN(l, "\t", 4)
		if len(f) == 4 {
			at, _ := strconv.ParseInt(f[2], 10, 64)
			out = append(out, newSession(f[0], f[1] == "1", f[3], at))
		}
	}
	return out
}

func openWindow(session string) (Capture, error) {
	pid, _ := strconv.Atoi(session)
	switch C.cap_open(C.int(pid)) {
	case 0:
		return &macCapture{}, nil
	case 1:
		return nil, errors.New("У этой сессии нет открытого окна")
	case 2:
		return nil, errors.New("Нет разрешения на запись экрана")
	}
	return nil, errors.New("Захват окна: " + C.GoString(C.cap_error()))
}

func (m *macCapture) Grab(r image.Rectangle) (*Frame, error) {
	var out unsafe.Pointer
	var w, h C.int
	n := C.cap_grab(C.int(r.Min.X), C.int(r.Min.Y), C.int(r.Dx()), C.int(r.Dy()), &m.seq, &out, &w, &h)
	if n < 0 {
		return nil, errors.New("Захват окна остановлен: " + C.GoString(C.cap_error()))
	}
	if n == 0 {
		return nil, nil
	}
	defer C.free(out)
	return &Frame{int(w), int(h), int(w) * 4, C.GoBytes(out, w*h*4)}, nil
}

func (m *macCapture) Close() { C.cap_close() }

type macKeys struct{}

func newKeyboard() Keyboard { return macKeys{} }

func (macKeys) GameInFront(session string) bool {
	pid, _ := strconv.Atoi(session)
	return pid > 0 && int(C.front_pid()) == pid
}
func (macKeys) Allowed() bool { return bool(C.keys_allowed()) }
func (macKeys) Send(k *Key, down bool) error {
	if !bool(C.keys_allowed()) {
		return errors.New("нет разрешения Универсальный доступ")
	}
	if C.key_send(C.uint16_t(k.mac), C.bool(down)) != 0 {
		return errors.New("система не приняла нажатие")
	}
	return nil
}

// onlyOne: false when another copy runs. The file stays locked until the program ends.
func onlyOne(path string) bool {
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC, 0o644)
	return err != nil || syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

func sayRunning() { os.Stderr.WriteString("MetroPult уже запущен\n") }

func screenAllowed() bool { return bool(C.cap_allowed()) }
func askScreen()          { C.cap_ask() }
func askKeys()            { C.keys_ask() }

func init() { // the window lives on the first thread, and the capture works only after the start of AppKit
	runtime.LockOSThread()
	C.mac_begin()
}

func runWindow(url string, _ func() bool) {
	u := C.CString(url)
	C.window_run(u)
}

//export goQuit
func goQuit() {
	if onQuit != nil {
		onQuit()
	}
}
