package main

import (
	"errors"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pEnumWindows         = user32.NewProc("EnumWindows")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pGetWindowText       = user32.NewProc("GetWindowTextW")
	pIsIconic            = user32.NewProc("IsIconic")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pClientToScreen      = user32.NewProc("ClientToScreen")
	pGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	pGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	pWindowFromPoint     = user32.NewProc("WindowFromPoint")
	pGetAncestor         = user32.NewProc("GetAncestor")
	pGetDC               = user32.NewProc("GetDC")
	pReleaseDC           = user32.NewProc("ReleaseDC")
	pSendInput           = user32.NewProc("SendInput")
	pSetDpiAware         = user32.NewProc("SetProcessDpiAwarenessContext")
	pMessageBox          = user32.NewProc("MessageBoxW")
	pCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	pSelectObject        = gdi32.NewProc("SelectObject")
	pBitBlt              = gdi32.NewProc("BitBlt")
	pDeleteObject        = gdi32.NewProc("DeleteObject")
	pDeleteDC            = gdi32.NewProc("DeleteDC")
	pQueryImageName      = kernel32.NewProc("QueryFullProcessImageNameW")
)

func init() { pSetDpiAware.Call(^uintptr(3)) } // per monitor v2 (-4): sizes in real pixels

type wrect struct{ L, T, R, B int32 }
type wpoint struct{ X, Y int32 }

func pidOf(hwnd uintptr) (pid uint32) {
	pGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return
}

// program tells the file name of a process and when it started, in unix seconds
func program(pid uint32) (string, int64) {
	const limited = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION: the name of the program, nothing of its memory
	h, err := syscall.OpenProcess(limited, false, pid)
	if err != nil {
		return "", 0
	}
	defer syscall.CloseHandle(h)
	b := make([]uint16, 1024)
	n := uint32(len(b))
	if r, _, _ := pQueryImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", 0
	}
	var made, x syscall.Filetime
	at := int64(0)
	if syscall.GetProcessTimes(h, &made, &x, &x, &x) == nil {
		at = made.Nanoseconds() / 1e9
	}
	return strings.ToLower(filepath.Base(syscall.UTF16ToString(b[:n]))), at
}

type gameWindow struct {
	hwnd uintptr
	area int64
}

var enumMu sync.Mutex
var enumFound map[uint32]gameWindow // the largest window of each process
var enumCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	if v, _, _ := pIsWindowVisible.Call(hwnd); v == 0 {
		return 1
	}
	var r wrect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	area := int64(r.R) * int64(r.B)
	ic, _, _ := pIsIconic.Call(hwnd) // a minimised window has no area
	if pid := pidOf(hwnd); (ic != 0 || r.R >= 200 && r.B >= 150) && (enumFound[pid].hwnd == 0 || area > enumFound[pid].area) {
		enumFound[pid] = gameWindow{hwnd, area}
	}
	return 1
})

func gameWindows() map[uint32]gameWindow {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFound = map[uint32]gameWindow{}
	pEnumWindows.Call(enumCB, 0)
	return enumFound
}

func listSessions() []Session {
	out := []Session{}
	for pid, w := range gameWindows() {
		name, at := program(pid)
		studio := strings.HasPrefix(name, "robloxstudio")
		if !studio && !strings.HasPrefix(name, "robloxplayer") && name != "windows10universal.exe" {
			continue
		}
		b := make([]uint16, 256)
		pGetWindowText.Call(w.hwnd, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		out = append(out, newSession(strconv.Itoa(int(pid)), studio, syscall.UTF16ToString(b), at))
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

type winCapture struct{ hwnd uintptr }

func openWindow(session string) (Capture, error) {
	pid, _ := strconv.Atoi(session)
	w := gameWindows()[uint32(pid)]
	if pid == 0 || w.hwnd == 0 {
		return nil, errors.New("У этой сессии нет открытого окна")
	}
	return &winCapture{w.hwnd}, nil
}

func (w *winCapture) Close() {}

// Grab copies the client area of the game window from the screen. Where another window lies on top nothing is read.
func (w *winCapture) Grab(r image.Rectangle) (*Frame, error) {
	time.Sleep(15 * time.Millisecond)
	var c wrect
	if ok, _, _ := pGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&c))); ok == 0 {
		return nil, errors.New("Окно Roblox закрыто")
	}
	if ic, _, _ := pIsIconic.Call(w.hwnd); ic != 0 || c.R <= 0 || c.B <= 0 {
		return nil, nil
	}
	var o wpoint
	pClientToScreen.Call(w.hwnd, uintptr(unsafe.Pointer(&o)))
	if r.Empty() {
		r = image.Rect(0, 0, int(c.R), int(c.B))
	} else {
		mid := wpoint{o.X + int32(r.Min.X+r.Dx()/2), o.Y + int32(r.Min.Y+r.Dy()/2)}
		top, _, _ := pWindowFromPoint.Call(uintptr(*(*uint64)(unsafe.Pointer(&mid))))
		if root, _, _ := pGetAncestor.Call(top, 2); root != w.hwnd && top != w.hwnd {
			return nil, nil
		}
	}
	W, H := r.Dx(), r.Dy()
	screen, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	defer pDeleteDC.Call(mem)
	head := struct {
		Size               uint32
		W, H               int32
		Planes, Bits       uint16
		Comp, Image        uint32
		XP, YP             int32
		Used, Important, _ uint32
	}{Size: 40, W: int32(W), H: int32(-H), Planes: 1, Bits: 32}
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, errors.New("Захват окна: нет памяти")
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	ok, _, _ := pBitBlt.Call(mem, 0, 0, uintptr(W), uintptr(H), screen, uintptr(int(o.X)+r.Min.X), uintptr(int(o.Y)+r.Min.Y), 0x00CC0020)
	f := newFrame(W, H)
	copy(f.Pix, unsafe.Slice((*byte)(bits), W*H*4))
	pSelectObject.Call(mem, old)
	if ok == 0 {
		return nil, errors.New("Захват окна: Windows не отдала картинку")
	}
	return f, nil
}

type winKeys struct{}

func newKeyboard() Keyboard { return winKeys{} }

func (winKeys) GameInFront(session string) bool {
	h, _, _ := pGetForegroundWindow.Call()
	return h != 0 && strconv.Itoa(int(pidOf(h))) == session
}
func (winKeys) Allowed() bool { return true }
func (winKeys) Send(k *Key, down bool) error {
	in := struct {
		Type  uint32
		_     uint32
		VK    uint16
		Scan  uint16
		Flags uint32
		Time  uint32
		_     uint32
		Extra uintptr
		_     [8]byte
	}{Type: 1, Scan: k.scan & 0xFF, Flags: 8}
	if k.scan&0x100 != 0 {
		in.Flags |= 1
	}
	if !down {
		in.Flags |= 2
	}
	if n, _, err := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); n != 1 {
		return err
	}
	return nil
}

// onlyOne: false when another copy runs. The file stays open, shared with nobody, until the program ends.
func onlyOne(path string) bool {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return true
	}
	_, err = syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, 0, 0)
	return err != syscall.Errno(32) // ERROR_SHARING_VIOLATION
}

func sayRunning() {
	t, _ := syscall.UTF16PtrFromString("MetroPult уже запущен")
	h, _ := syscall.UTF16PtrFromString("MetroPult")
	pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(h)), 0x40)
}

func screenAllowed() bool { return true }
func askScreen()          {}
func askKeys()            {}

// runWindow opens the page as an application window of Edge (part of Windows 10 and 11), else in the usual browser, and
// returns when the page has been closed.
func runWindow(url string, open func() bool) {
	started := false
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		exe := filepath.Join(os.Getenv(v), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(exe); err == nil {
			started = exec.Command(exe, "--app="+url, "--window-size=1100,800").Start() == nil
			break
		}
	}
	if !started && exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start() != nil {
		t, _ := syscall.UTF16PtrFromString("Не удалось открыть окно программы")
		h, _ := syscall.UTF16PtrFromString("MetroPult")
		pMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(h)), 0x10)
		return
	}
	for i := 0; i < 60 && !open(); i++ {
		time.Sleep(500 * time.Millisecond)
	}
	for gone := 0; gone < 10; time.Sleep(500 * time.Millisecond) {
		if open() {
			gone = 0
		} else {
			gone++
		}
	}
	if onQuit != nil {
		onQuit()
	}
}
