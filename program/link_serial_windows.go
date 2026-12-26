package main

import (
	"bytes"
	"errors"
	"sort"
	"sync"
	"syscall"
	"unsafe"
)

var (
	pSetCommState    = kernel32.NewProc("SetCommState")
	pGetCommState    = kernel32.NewProc("GetCommState")
	pSetCommTimeouts = kernel32.NewProc("SetCommTimeouts")
	pRegEnumValue    = syscall.NewLazyDLL("advapi32.dll").NewProc("RegEnumValueW")
)

type dcb struct {
	Len, Baud, Flags        uint32
	_, XonLim, XoffLim      uint16
	Size, Parity, Stop      byte
	Xon, Xoff, Err, EOF, Ev byte
	_                       uint16
}

type serialLink struct {
	name   string
	h      syscall.Handle
	mu     sync.Mutex
	closed bool
}

func openSerial(port string, baud int, recv func(string), lost func(Link, error)) (Link, error) {
	name, _ := syscall.UTF16PtrFromString(`\\.\` + port)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, errors.New(port + ": " + err.Error())
	}
	d := dcb{}
	d.Len = uint32(unsafe.Sizeof(d))
	pGetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d)))
	d.Baud, d.Size, d.Parity, d.Stop = uint32(baud), 8, 0, 0
	d.Flags = 1 | 1<<4 | 1<<12 // binary, DTR and RTS on: a Leonardo talks only then
	if ok, _, err := pSetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d))); ok == 0 {
		syscall.CloseHandle(h)
		return nil, errors.New(port + ": " + err.Error())
	}
	// a read comes back at once with what there is, after 20 ms with nothing: writes wait for reads on one handle
	t := [5]uint32{0xFFFFFFFF, 0xFFFFFFFF, 20, 0, 500}
	pSetCommTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&t)))
	s := &serialLink{name: port, h: h}
	go func() {
		err := s.read(recv)
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if !closed {
			lost(s, err)
		}
		syscall.CloseHandle(h)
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
		var n uint32
		if err := syscall.ReadFile(s.h, b, &n, nil); err != nil {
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
	var n uint32
	return syscall.WriteFile(s.h, []byte(line), &n, nil)
}

func (s *serialLink) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func serialPorts() []string {
	out := []string{}
	key, _ := syscall.UTF16PtrFromString(`HARDWARE\DEVICEMAP\SERIALCOMM`)
	var h syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, key, 0, syscall.KEY_READ, &h) != nil {
		return out
	}
	defer syscall.RegCloseKey(h)
	for i := 0; ; i++ {
		var name, val [256]uint16
		nl, vl, typ := uint32(256), uint32(512), uint32(0)
		r, _, _ := pRegEnumValue.Call(uintptr(h), uintptr(i), uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nl)), 0,
			uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&val[0])), uintptr(unsafe.Pointer(&vl)))
		if r != 0 {
			break
		}
		out = append(out, syscall.UTF16ToString(val[:]))
	}
	sort.Strings(out)
	return out
}
