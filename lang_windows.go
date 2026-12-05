//go:build windows

package main

import "golang.org/x/sys/windows"

// The tool speaks French if Windows is in French, English otherwise.
// It only asks Windows for the display language code (GetUserDefaultUILanguage), nothing else.

var procUILang = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

var french = func() bool {
	id, _, _ := procUILang.Call()
	return id&0x3ff == 0x0c // LANG_FRENCH (any country: France, Belgium, Canada, Switzerland...)
}()

// tr returns the French or English text.
func tr(fr, en string) string {
	if french {
		return fr
	}
	return en
}
