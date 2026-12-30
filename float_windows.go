package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
)

const canFloat = true

const (
	wsPopup         = 0x80000000
	exTopmost       = 0x00000008
	exTransparent   = 0x00000020 // with exLayered: clicks pass through
	exToolWindow    = 0x00000080 // no taskbar button
	exLayered       = 0x00080000
	exNoActivate    = 0x08000000 // never takes the keyboard from a game
	exNoSurface     = 0x00200000 // WS_EX_NOREDIRECTIONBITMAP: nothing solid behind the page
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmMouseActivate = 0x0021
	wmThrough       = 0x8001 // WM_APP + 1
	swpNoActivate   = 0x0010
	swpShowWindow   = 0x0040
	minFloat        = 120
	maxFloat        = 2000
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")
	ole32  = syscall.NewLazyDLL("ole32.dll")
	kern32 = syscall.NewLazyDLL("kernel32.dll")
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
	p.X = max(x-edge, min(x+w-edge, p.X))
	p.Y = max(y-edge, min(y+h-edge, p.Y))
}

// runFloat shows the PNGtuber in a see-through window above other programs.
func runFloat(dir string, through bool) {
	runtime.LockOSThread()
	log.SetOutput(io.Discard)
	answered := false
	answer := func(s string) {
		if !answered {
			answered = true
			fmt.Println(s)
		}
	}
	if v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || v == "" {
		answer("The floating window needs Microsoft Edge WebView2, which this PC doesn't have. Install the WebView2 Runtime from Microsoft, then try again.")
		return
	}
	ole32.NewProc("CoInitializeEx").Call(0, 2)
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		p.Call(^uintptr(3)) // per monitor, v2
	}

	place := readPlace(dir)
	place.Through = through
	place.onScreen()

	var web *edge.Chromium
	setPos := user32.NewProc("SetWindowPos")
	defProc := user32.NewProc("DefWindowProcW")
	setStyle := user32.NewProc("SetWindowLongW")
	baseStyle := uint32(exTopmost | exToolWindow | exNoActivate | exNoSurface)
	applyThrough := func(hwnd uintptr) {
		style := baseStyle
		if place.Through {
			style |= exLayered | exTransparent
		}
		setStyle.Call(hwnd, ^uintptr(19), uintptr(style)) // GWL_EXSTYLE
		if place.Through {
			user32.NewProc("SetLayeredWindowAttributes").Call(hwnd, 0, 255, 2) // or it would vanish
		}
	}
	proc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case wmThrough:
			place.Through = wp == 1
			applyThrough(hwnd)
			place.save(dir)
			return 0
		case wmMouseActivate:
			return 3 // MA_NOACTIVATE
		case wmClose:
			place.save(dir)
			user32.NewProc("DestroyWindow").Call(hwnd)
			return 0
		case wmDestroy:
			user32.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		r, _, _ := defProc.Call(hwnd, msg, wp, lp)
		return r
	})

	name, _ := syscall.UTF16PtrFromString("PNGPuppetFloat")
	title, _ := syscall.UTF16PtrFromString("PNG Puppet floating window")
	inst, _, _ := kern32.NewProc("GetModuleHandleW").Call(0)
	class := struct {
		size, style                     uint32
		proc                            uintptr
		clsExtra, wndExtra              int32
		inst, icon, cursor, brush, menu uintptr
		name                            *uint16
		iconSm                          uintptr
	}{proc: proc, inst: inst, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class)))
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(uintptr(baseStyle), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)),
		wsPopup, uintptr(place.X), uintptr(place.Y), uintptr(place.Size), uintptr(place.Size), 0, 0, inst, 0)
	if hwnd == 0 {
		answer("Windows could not open the floating window: " + err.Error())
		return
	}

	// Blurring an empty area makes Windows use the window's own transparency.
	region, _, _ := gdi32.NewProc("CreateRectRgn").Call(0, 0, ^uintptr(0), ^uintptr(0))
	blur := struct {
		flags  uint32
		enable int32
		region uintptr
		max    int32
	}{flags: 3, enable: 1, region: region}
	dwmapi.NewProc("DwmEnableBlurBehindWindow").Call(hwnd, uintptr(unsafe.Pointer(&blur)))
	gdi32.NewProc("DeleteObject").Call(region)

	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "00FFFFFF") // see-through from the start, not white
	web = edge.NewChromium()
	web.DataPath = filepath.Join(dir, "webview")
	web.SetErrorCallback(func(err error) { answer("The floating window could not open: " + err.Error()) })
	move := func() {
		setPos.Call(hwnd, ^uintptr(0), uintptr(place.X), uintptr(place.Y), uintptr(place.Size), uintptr(place.Size), swpNoActivate|swpShowWindow) // HWND_TOPMOST
		web.NotifyParentWindowPositionChanged()
	}
	cursor := func() (p point) {
		user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
		return p
	}
	var grab point // where on the window it is being held
	web.MessageCallback = func(m string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		switch m {
		case "grab":
			c := cursor()
			grab = point{c.X - int32(place.X), c.Y - int32(place.Y)}
		case "move":
			c := cursor()
			place.X, place.Y = int(c.X-grab.X), int(c.Y-grab.Y)
			move()
		case "drop":
			place.onScreen()
			move()
			place.save(dir)
		case "bigger", "smaller": // grows from the feet
			old := place.Size
			if m == "bigger" {
				place.Size = min(maxFloat, old*11/10)
			} else {
				place.Size = max(minFloat, old*10/11)
			}
			place.X -= (place.Size - old) / 2
			place.Y -= place.Size - old
			place.onScreen()
			move()
			web.Resize()
			place.save(dir)
		}
	}
	web.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
		answer("ready")
	}
	web.ProcessFailedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2ProcessFailedEventArgs) {
		place.save(dir)
		os.Exit(1) // the page's button shows it closed
	}
	web.Embed(hwnd)
	web.SetBackgroundColour(0, 0, 0, 0)
	if s, err := web.GetSettings(); err == nil {
		s.PutAreDefaultContextMenusEnabled(false)
		s.PutIsStatusBarEnabled(false)
		s.PutIsZoomControlEnabled(false)
		s.PutAreDevToolsEnabled(false)
	}
	web.Resize()
	applyThrough(hwnd)
	user32.NewProc("ShowWindow").Call(hwnd, 4) // SW_SHOWNOACTIVATE
	move()
	web.Navigate("http://localhost:" + localPort + "/float")

	post := user32.NewProc("PostMessageW")
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			if v, ok := strings.CutPrefix(in.Text(), "through "); ok {
				on := uintptr(0)
				if v == "true" {
					on = 1
				}
				post.Call(hwnd, wmThrough, on, 0)
			}
		}
		post.Call(hwnd, wmClose, 0, 0)
	}()

	var msg struct {
		hwnd    uintptr
		message uint32
		wp, lp  uintptr
		time    uint32
		pt      point
		private uint32
	}
	get, translate, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		translate.Call(uintptr(unsafe.Pointer(&msg)))
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
