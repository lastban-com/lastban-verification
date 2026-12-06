//go:build windows

package main

// The window of the tool. Its page is ui.html, built into the .exe: the window loads nothing from the
// internet. It uses Microsoft Edge WebView2, the web view built into Windows 10 and 11.
//
// The page can ask the program for four things only (see Bind below): start the check with a code,
// close the window, open one of the two Lastban web addresses in the browser, and copy a text.

import (
	_ "embed"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed ui.html
var uiHTML string

// Addresses the page is allowed to open in the browser.
var allowedLinks = map[string]bool{
	"https://github.com/lastban-com/lastban-verification": true,
	"https://lastban.com/":                                true,
}

// runWindow shows the window and returns true, or returns false if this PC cannot show it.
func runWindow(server, code string) bool {
	runtime.LockOSThread()
	scale := func(n uint) uint { // the window size is in pixels: follow the Windows display zoom
		dpi, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetDpiForSystem").Call()
		if dpi == 0 {
			dpi = 96
		}
		return n * uint(dpi) / 96
	}
	data := ""
	if p := akPath(); p != "" {
		data = filepath.Join(filepath.Dir(p), "webview") // %LOCALAPPDATA%\Lastban\webview, never next to the .exe
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  data,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "Lastban - " + tr("Vérification du PC", "PC check"),
			Width:  scale(460),
			Height: scale(640),
			IconId: 1, // the icon built into the .exe (winres/)
			Center: true,
		},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()
	w.SetSize(int(scale(460)), int(scale(640)), webview2.HintFixed)

	// eval runs JavaScript in the page from any goroutine.
	eval := func(fn string, args ...any) {
		parts := make([]string, len(args))
		for i, a := range args {
			b, _ := json.Marshal(a)
			parts[i] = string(b)
		}
		js := "ui." + fn + "(" + strings.Join(parts, ",") + ")"
		w.Dispatch(func() { w.Eval(js) })
	}

	busy := false
	w.Bind("lbStart", func(c string) {
		if busy {
			return
		}
		busy = true
		go func() { // the check takes a few seconds: never block the window
			runtime.LockOSThread()
			o := check(server, c, guiProgress(eval))
			eval("result", o)
			w.Dispatch(func() { busy = false })
		}()
	})
	w.Bind("lbClose", func() { w.Terminate() })
	w.Bind("lbOpen", func(u string) {
		if allowedLinks[u] {
			windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(u), nil, nil, windows.SW_SHOWNORMAL)
		}
	})
	w.Bind("lbCopy", func(t string) { copyText(t) })

	boot, _ := json.Marshal(map[string]any{"lang": tr("fr", "en"), "version": version, "code": normCode(code)})
	w.Init("window.LB = " + string(boot) + ";")
	w.SetHtml(uiHTML)
	w.Run()
	return true
}

type guiProgress func(fn string, args ...any)

func (g guiProgress) step(n int, msg string) { g("step", n, msg) }
func (g guiProgress) done(n int, msg string) { g("done", n, msg) }

// copyText puts a text (the PC reference) in the Windows clipboard.
func copyText(t string) {
	u := windows.NewLazySystemDLL("user32.dll")
	k := windows.NewLazySystemDLL("kernel32.dll")
	s, err := windows.UTF16FromString(t)
	if err != nil {
		return
	}
	if r, _, _ := u.NewProc("OpenClipboard").Call(0); r == 0 {
		return
	}
	defer u.NewProc("CloseClipboard").Call()
	u.NewProc("EmptyClipboard").Call()
	const gmemMoveable, cfUnicodeText = 0x0002, 13
	h, _, _ := k.NewProc("GlobalAlloc").Call(gmemMoveable, uintptr(len(s)*2))
	if h == 0 {
		return
	}
	p, _, _ := k.NewProc("GlobalLock").Call(h)
	if p == 0 {
		return
	}
	k.NewProc("RtlMoveMemory").Call(p, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)*2))
	k.NewProc("GlobalUnlock").Call(h)
	u.NewProc("SetClipboardData").Call(cfUnicodeText, h)
}
