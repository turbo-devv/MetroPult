package main

/*
#cgo LDFLAGS: -lutil
#include <errno.h>
#include <stdlib.h>
#include <fcntl.h>
#include <sys/ioctl.h>
#include <termios.h>
#include <unistd.h>
#include <util.h>
#include <IOKit/serial/ioss.h>

static int serial_open(const char *path, int baud) {
	int fd = open(path, O_RDWR | O_NOCTTY | O_NONBLOCK);
	if (fd < 0) return -errno;
	struct termios t;
	if (tcgetattr(fd, &t) < 0) { int e = errno; close(fd); return -e; }
	cfmakeraw(&t);
	t.c_cflag |= CLOCAL | CREAD | CS8;
	t.c_cc[VMIN] = 0;
	t.c_cc[VTIME] = 2;
	cfsetspeed(&t, B9600);
	if (tcsetattr(fd, TCSANOW, &t) < 0) { int e = errno; close(fd); return -e; }
	speed_t s = baud;
	if (ioctl(fd, IOSSIOSPEED, &s) < 0) {     // a pseudo terminal has no such call
		cfsetspeed(&t, baud);
		tcsetattr(fd, TCSANOW, &t);
	}
	ioctl(fd, TIOCEXCL);
	fcntl(fd, F_SETFL, 0);
	return fd;
}
static int pty_open(int *slave, char *name) {
	int m;
	return openpty(&m, slave, name, 0, 0) < 0 ? -errno : m;
}
*/
import "C"

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

type serialLink struct {
	name   string
	fd     int
	mu     sync.Mutex
	closed bool
}

func openSerial(port string, baud int, recv func(string), lost func(Link, error)) (Link, error) {
	cs := C.CString(port)
	defer C.free(unsafe.Pointer(cs))
	fd := int(C.serial_open(cs, C.int(baud)))
	if fd < 0 {
		return nil, errors.New(port + ": " + syscall.Errno(-fd).Error())
	}
	s := &serialLink{name: port, fd: fd}
	go func() {
		err := s.read(recv)
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if !closed {
			lost(s, err)
		}
		syscall.Close(fd)
	}()
	return s, nil
}

func (s *serialLink) read(recv func(string)) error {
	var acc []byte
	b := make([]byte, 256)
	for {
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return nil
		}
		n, err := syscall.Read(s.fd, b)
		if err == syscall.EINTR || err == syscall.EAGAIN {
			continue
		}
		if err != nil {
			return err
		}
		acc = append(acc, b[:n]...)
		for {
			i := bytes.IndexByte(acc, '\n')
			if i < 0 {
				break
			}
			recv(string(acc[:i]))
			acc = acc[i+1:]
		}
		if len(acc) > 1000 {
			acc = nil
		}
	}
}

func (s *serialLink) Name() string { return s.name }

func (s *serialLink) Write(line string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("порт закрыт")
	}
	_, err := syscall.Write(s.fd, []byte(line))
	return err
}

func (s *serialLink) Close() { // the reading loop closes the file itself
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func serialPorts() []string {
	out := []string{}
	l, _ := filepath.Glob("/dev/cu.*")
	for _, p := range l {
		if !strings.Contains(p, "Bluetooth") && !strings.Contains(p, "debug-console") {
			out = append(out, p)
		}
	}
	return out
}

// openPTY makes a pair of pseudo terminals: the simulated board of the tests sits on the first one.
func openPTY() (master int, slave int, name string, err error) {
	var sl C.int
	buf := (*C.char)(C.malloc(1024))
	defer C.free(unsafe.Pointer(buf))
	m := int(C.pty_open(&sl, buf))
	if m < 0 {
		return 0, 0, "", syscall.Errno(-m)
	}
	return m, int(sl), C.GoString(buf), nil
}
