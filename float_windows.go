package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const canFloat = true

const (
	wsPopup          = 0x80000000
	exTopmost        = 0x00000008
	exTransparent    = 0x00000020 // clicks pass through
	exToolWindow     = 0x00000080 // no taskbar button
	exLayered        = 0x00080000 // the picture decides what is see-through
	exNoActivate     = 0x08000000 // never takes the keyboard from a game
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmMouseActivate  = 0x0021
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmMouseWheel     = 0x020A
	wmCaptureChanged = 0x0215
	wmMouseLeave     = 0x02A3
	wmThrough        = 0x8001 // WM_APP + 1
	swpNoActivate    = 0x0010
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	minFloat         = 120
	maxFloat         = 2000
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	kern32 = syscall.NewLazyDLL("kernel32.dll")

	defWindowProc = user32.NewProc("DefWindowProcW")
	updateLayered = user32.NewProc("UpdateLayeredWindow")
)

type point struct{ X, Y int32 }

func hideConsole(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// metric reads a size or position of the whole desktop.
func metric(i int) int {
	r, _, _ := user32.NewProc("GetSystemMetrics").Call(uintptr(i))
	return int(int32(r))
}

// visible tells whether the middle of the window is on a monitor. Monitors of
// different sizes leave gaps in the desktop that nothing shows.
func (p *floatPlace) visible() bool {
	mid := uint64(uint32(p.X+p.Size/2)) | uint64(uint32(p.Y+p.Size/2))<<32 // a POINT, passed by value
	m, _, _ := user32.NewProc("MonitorFromPoint").Call(uintptr(mid), 0)
	return m != 0
}

// onScreen keeps the window where it can be reached, even if a monitor is gone.
func (p *floatPlace) onScreen() {
	x, y, w, h := metric(76), metric(77), metric(78), metric(79)
	if p.Size == 0 || !p.visible() { // first time, or lost: bottom right of the main screen
		p.Size = max(minFloat, metric(1)*2/5)
		p.X, p.Y = metric(0)-p.Size-24, metric(1)-p.Size-64
	}
	p.Size = max(minFloat, min(maxFloat, p.Size))
	edge := p.Size / 2
	p.X = max(x-edge, min(x+w-edge-1, p.X))
	p.Y = max(y-edge, min(y+h-edge-1, p.Y))
}

// canvas is a picture in memory that Windows can put on the screen.
type canvas struct {
	dc, bitmap uintptr
	size       int
	pix        []byte
}

func newCanvas(size int) (*canvas, error) {
	dc, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(0)
	head := struct {
		size         uint32
		w, h         int32
		planes, bits uint16
		rest         [6]uint32
	}{w: int32(size), h: -int32(size), planes: 1, bits: 32} // negative: top row first
	head.size = uint32(unsafe.Sizeof(head))
	var bits unsafe.Pointer
	bitmap, _, err := gdi32.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		gdi32.NewProc("DeleteDC").Call(dc)
		return nil, err
	}
	gdi32.NewProc("SelectObject").Call(dc, bitmap)
	return &canvas{dc, bitmap, size, unsafe.Slice((*byte)(bits), size*size*4)}, nil
}

func (c *canvas) free() {
	gdi32.NewProc("DeleteDC").Call(c.dc)
	gdi32.NewProc("DeleteObject").Call(c.bitmap)
}

// floatWindow is the PNGtuber above other programs. Windows gets a finished
// picture with its own transparency, so there is no background at all, and
// clicks beside the PNGtuber reach whatever is underneath.
type floatWindow struct {
	hwnd    uintptr
	dir     string
	place   floatPlace
	puppet  *floatPuppet
	canvas  *canvas
	opened  time.Time
	rest    time.Time // no drawing before this, so a slow PC keeps up
	hover   bool
	held    bool
	grab    point // where on the window it is being held
	wheel   int
	changed bool // moved, so show it even if the picture is the same
}

func (f *floatWindow) style() uintptr {
	s := uintptr(exTopmost | exToolWindow | exNoActivate | exLayered)
	if f.place.Through {
		s |= exTransparent
	}
	return s
}

func (f *floatWindow) show() error {
	size := f.place.Size
	if f.canvas == nil || f.canvas.size != size {
		c, err := newCanvas(size)
		if err != nil {
			return err
		}
		if f.canvas != nil {
			f.canvas.free()
		}
		f.canvas, f.puppet.drawn = c, ""
	}
	outline := f.hover || f.held || time.Since(f.opened) < 4*time.Second // easy to spot when it opens
	began := time.Now()
	if !f.puppet.draw(f.canvas.pix, size, outline) && !f.changed {
		return nil
	}
	f.changed = false
	at, area, from := point{int32(f.place.X), int32(f.place.Y)}, point{int32(size), int32(size)}, point{}
	blend := [4]byte{0, 0, 255, 1} // use the picture's own transparency
	ok, _, err := updateLayered.Call(f.hwnd, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&area)),
		f.canvas.dc, uintptr(unsafe.Pointer(&from)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	f.rest = time.Now().Add(2 * time.Since(began))
	if ok == 0 {
		f.puppet.drawn = "" // try again next time
		return err
	}
	return nil
}

func (f *floatWindow) drop() {
	if f.held {
		f.held = false
		f.place.onScreen()
		f.changed = true
		f.place.save(f.dir)
	}
}

// resize grows or shrinks it from the feet.
func (f *floatWindow) resize(bigger bool) {
	old := f.place.Size
	if bigger {
		f.place.Size = min(maxFloat, old*11/10)
	} else {
		f.place.Size = max(minFloat, old*10/11)
	}
	f.place.X -= (f.place.Size - old) / 2
	f.place.Y -= f.place.Size - old
	f.place.onScreen()
	f.place.save(f.dir)
}

// menu is what a right-click shows. The main program carries out the choices.
func (f *floatWindow) menu() {
	home := "http://localhost:" + localPort
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	add := func(id, flags uintptr, text string) {
		t, _ := syscall.UTF16PtrFromString(text)
		user32.NewProc("AppendMenuW").Call(m, flags, id, uintptr(unsafe.Pointer(t)))
	}
	add(1, 0, "Settings and phone (opens in your browser)")
	add(2, 0, "Let clicks go through it")
	add(0, 0x800, "") // a line
	add(3, 0, "Hide PNGtuber")
	var at point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&at)))
	// A menu needs a window that can take the keyboard, which this one never
	// does, so it gets a hidden one of its own.
	kind, _ := syscall.UTF16PtrFromString("STATIC")
	owner, _, _ := user32.NewProc("CreateWindowExW").Call(exToolWindow|exTopmost, uintptr(unsafe.Pointer(kind)), 0, wsPopup, uintptr(at.X), uintptr(at.Y), 1, 1, 0, 0, 0, 0)
	user32.NewProc("SetForegroundWindow").Call(owner)
	pick, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x100, uintptr(at.X), uintptr(at.Y), 0, owner, 0) // TPM_RETURNCMD
	user32.NewProc("DestroyWindow").Call(owner)
	user32.NewProc("DestroyMenu").Call(m)
	set := func(body string) {
		if r, err := http.Post(home+"/api/float", "application/json", strings.NewReader(body)); err == nil {
			r.Body.Close()
		}
	}
	switch pick {
	case 1:
		openBrowser(home)
	case 2:
		go set(`{"on":true,"through":true}`)
	case 3:
		go set(`{"on":false}`)
	}
}

func (f *floatWindow) message(hwnd, msg, wp, lp uintptr) uintptr {
	cursor := func() (p point) {
		user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
		return p
	}
	switch msg {
	case wmTimer:
		if time.Now().After(f.rest) {
			f.show()
		}
		return 0
	case wmThrough:
		f.place.Through = wp == 1
		user32.NewProc("SetWindowLongW").Call(hwnd, ^uintptr(19), f.style()) // GWL_EXSTYLE
		if f.place.Through {
			f.hover = false
		}
		f.place.save(f.dir)
		return 0
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE
	case wmLButtonDown:
		c := cursor()
		f.grab, f.held = point{c.X - int32(f.place.X), c.Y - int32(f.place.Y)}, true
		user32.NewProc("SetCapture").Call(hwnd)
		return 0
	case wmMouseMove:
		if !f.hover {
			f.hover = true
			track := struct {
				size, flags uint32
				hwnd        uintptr
				time        uint32
			}{flags: 2, hwnd: hwnd} // TME_LEAVE
			track.size = uint32(unsafe.Sizeof(track))
			user32.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&track)))
		}
		if f.held {
			c := cursor()
			f.place.X, f.place.Y = int(c.X-f.grab.X), int(c.Y-f.grab.Y)
			user32.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(f.place.X), uintptr(f.place.Y), 0, 0, swpNoActivate|swpNoSize|4) // keeps its place in the stack
		}
		return 0
	case wmMouseLeave:
		f.hover = false
		return 0
	case wmLButtonUp:
		user32.NewProc("ReleaseCapture").Call()
		f.drop()
		return 0
	case wmRButtonUp:
		f.menu()
		return 0
	case wmCaptureChanged:
		f.drop()
		return 0
	case wmMouseWheel:
		for f.wheel += int(int16(wp >> 16)); f.wheel >= 120; f.wheel -= 120 {
			f.resize(true)
		}
		for ; f.wheel <= -120; f.wheel += 120 {
			f.resize(false)
		}
		return 0
	case wmClose:
		f.place.save(f.dir)
		user32.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

func (f *floatWindow) open() error {
	name, _ := syscall.UTF16PtrFromString("PNGPuppetFloat")
	title, _ := syscall.UTF16PtrFromString("PNG Puppet floating window")
	inst, _, _ := kern32.NewProc("GetModuleHandleW").Call(0)
	hand, _, _ := user32.NewProc("LoadCursorW").Call(0, 32646) // IDC_SIZEALL
	class := struct {
		size, style                     uint32
		proc                            uintptr
		clsExtra, wndExtra              int32
		inst, icon, cursor, brush, menu uintptr
		name                            *uint16
		iconSm                          uintptr
	}{proc: syscall.NewCallback(f.message), inst: inst, cursor: hand, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class)))
	var err error
	f.hwnd, _, err = user32.NewProc("CreateWindowExW").Call(f.style(), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)),
		wsPopup, uintptr(f.place.X), uintptr(f.place.Y), uintptr(f.place.Size), uintptr(f.place.Size), 0, 0, inst, 0)
	if f.hwnd == 0 {
		return err
	}
	f.opened = time.Now()
	if err := f.show(); err != nil {
		return err
	}
	user32.NewProc("ShowWindow").Call(f.hwnd, 4)                                                            // SW_SHOWNOACTIVATE
	user32.NewProc("SetWindowPos").Call(f.hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoActivate|swpNoSize|swpNoMove) // HWND_TOPMOST
	if t, _, err := user32.NewProc("SetTimer").Call(f.hwnd, 1, 16, 0); t == 0 {
		return err
	}
	return nil
}

func runFloat(dir string, through bool) {
	runtime.LockOSThread()
	log.SetOutput(io.Discard)
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // per monitor, v2
	}
	go os.RemoveAll(filepath.Join(dir, "webview")) // left by versions before 1.6.0

	f := &floatWindow{dir: dir, place: readPlace(dir), puppet: newFloatPuppet(dir)}
	f.place.Through = through
	f.place.onScreen()
	go f.puppet.follow("http://127.0.0.1:" + localPort)
	if err := f.open(); err != nil {
		var code syscall.Errno
		errors.As(err, &code)
		fmt.Printf("Windows could not open the floating window: %v (%d)\n", err, code)
		return
	}
	fmt.Println("ready")

	post := user32.NewProc("PostMessageW")
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if v, ok := strings.CutPrefix(in.Text(), "through "); ok {
				on := uintptr(0)
				if v == "true" {
					on = 1
				}
				post.Call(f.hwnd, wmThrough, on, 0)
			}
		}
		post.Call(f.hwnd, wmClose, 0, 0)
	}()

	var msg struct {
		hwnd    uintptr
		message uint32
		wp, lp  uintptr
		time    uint32
		pt      point
		private uint32
	}
	get, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
