package main

// PropBook's own window on Windows. The journal page runs inside Microsoft's WebView2 (the engine
// behind Edge, built into Windows 10 and 11), hosted in a window that belongs to PropBook.exe.
// The taskbar button, Alt+Tab and pins therefore show PropBook's icon and start PropBook, not Edge.
// If WebView2 isn't installed, PropBook falls back to opening an Edge/Chrome app window as before.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

var (
	pGetWindowRect    = user32.NewProc("GetWindowRect")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pShowWindow       = user32.NewProc("ShowWindow")
	pIsZoomed         = user32.NewProc("IsZoomed")
	pIsIconic         = user32.NewProc("IsIconic")
	pMonitorFromRect  = user32.NewProc("MonitorFromRect")
	pSetForegroundWnd = user32.NewProc("SetForegroundWindow")

	pDwmSetWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

type winRect struct{ Left, Top, Right, Bottom int32 }

type savedPlace struct {
	X, Y, W, H int32
	Max        bool
}

func placeFile() string { return filepath.Join(dataDir, "window.json") }

func loadPlace() (savedPlace, bool) {
	var p savedPlace
	b, err := os.ReadFile(placeFile())
	if err != nil || json.Unmarshal(b, &p) != nil || p.W < 600 || p.H < 400 {
		return p, false
	}
	// only if that spot is still on a screen (monitors change)
	r := winRect{p.X, p.Y, p.X + p.W, p.Y + p.H}
	if m, _, _ := pMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0); m == 0 { // MONITOR_DEFAULTTONULL
		return p, false
	}
	return p, true
}

// rememberPlace saves the window's size and position every few seconds, so PropBook reopens where you left it.
func rememberPlace(hwnd uintptr, stop chan struct{}) {
	var last savedPlace
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if r(pIsIconic.Call(hwnd)) != 0 { // minimised: keep the last real spot
			continue
		}
		max := r(pIsZoomed.Call(hwnd)) != 0
		p := last
		p.Max = max
		if !max {
			var rc winRect
			pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			p.X, p.Y, p.W, p.H = rc.Left, rc.Top, rc.Right-rc.Left, rc.Bottom-rc.Top
		}
		if p != last && p.W >= 600 {
			last = p
			b, _ := json.Marshal(p)
			os.WriteFile(placeFile(), b, 0o644)
		}
	}
}

// runNativeWindow shows the journal in PropBook's own window and returns once it's closed. It returns false
// straight away if WebView2 isn't available, so the caller can use a browser window instead.
func runNativeWindow(url string) (ran bool) {
	if os.Getenv("PROPBOOK_BROWSER_WINDOW") != "" { // escape hatch: the old Edge/Chrome window
		return false
	}
	defer func() { // anything going wrong in WebView2 falls back to the browser window instead of crashing
		if recover() != nil && !ran {
			ran = false
		}
	}()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserCacheDir()
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(base, "PropBook", "webview"),
		AutoFocus: true,
		// the library only turns on the right-click menu (Copy, Paste, spelling) together with developer tools
		Debug: true,
		WindowOptions: webview2.WindowOptions{
			Title: "PropBook", Width: 1400, Height: 920, IconId: 1, Center: true,
		},
	})
	if w == nil {
		return false
	}
	hwnd := uintptr(w.Window())
	w.SetSize(900, 600, webview2.HintMin)
	if p, ok := loadPlace(); ok {
		pSetWindowPos.Call(hwnd, 0, uintptr(p.X), uintptr(p.Y), uintptr(p.W), uintptr(p.H), 0x0004|0x0010) // NOZORDER|NOACTIVATE
		if p.Max {
			pShowWindow.Call(hwnd, 3) // SW_MAXIMIZE
		}
	}
	// the big and small taskbar icons, sharp at any display scaling
	// (a picture the user put in Documents\PropBook wins, as it does for the window icon elsewhere)
	if big, small := customWindowIcons(); big != 0 {
		pSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
		if small != 0 {
			pSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
		}
	} else if exe, err := os.Executable(); err == nil {
		if big, small := loadIcons(exe); big != 0 {
			pSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
			if small != 0 {
				pSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
			}
		}
	}
	if exe, err := os.Executable(); err == nil {
		setWindowIdentity(hwnd, exe) // same taskbar identity as before, so an existing PropBook pin groups with it
	}
	pSetForegroundWnd.Call(hwnd)

	stop := make(chan struct{})
	go rememberPlace(hwnd, stop)
	var restart *string
	go func() {
		select {
		case c := <-restartCh:
			restart = &c
			w.Dispatch(w.Terminate)
		case <-stop:
		}
	}()
	// the page tells the window whether it's in dark mode, so the title bar matches (Windows 10 2004+ / 11)
	w.Bind("pbTitleBar", func(dark bool) {
		v := int32(0)
		if dark {
			v = 1
		}
		pDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&v)), 4) // DWMWA_USE_IMMERSIVE_DARK_MODE
	})
	w.Navigate(url)
	ran = true
	w.Run() // until the window is closed (or an update asks it to close)
	close(stop)
	w.Destroy()
	if restart != nil {
		time.Sleep(700 * time.Millisecond) // let WebView2's helper processes let go of the profile
		relaunch(*restart)
	}
	return true
}
