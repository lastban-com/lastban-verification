//go:build windows

package main

// Text version of the tool, used for --cleanup, with --console, or when the window cannot be shown.

import (
	"bufio"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// openConsole gives the program a text console. The .exe is built as a window program (no black
// console flashing up), so it first tries the console it was started from, then opens a new one.
func openConsole() {
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		return // already has somewhere to write (started from a terminal, or output redirected)
	}
	k := windows.NewLazySystemDLL("kernel32.dll")
	const attachParent = ^uintptr(0) // ATTACH_PARENT_PROCESS
	if r, _, _ := k.NewProc("AttachConsole").Call(attachParent); r == 0 {
		k.NewProc("AllocConsole").Call()
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
	k.NewProc("SetConsoleOutputCP").Call(65001) // UTF-8, for accents
}

func say(mark, msg string) { fmt.Println("  " + mark + " " + msg) }

type consoleProgress struct{}

func (consoleProgress) step(n int, msg string) { fmt.Println("  … " + msg + "...") }
func (consoleProgress) done(n int, msg string) { say("✓", msg+".") }

// runConsole asks for the code if needed, runs the check and prints the result.
func runConsole(server, code string) bool {
	in := bufio.NewReader(os.Stdin)
	for tries := 0; !codeRe.MatchString(normCode(code)); tries++ {
		if tries > 0 {
			say("✗", tr("Le code fait 6 caractères (lettres et chiffres), comme affiché par le serveur de jeu.",
				"The code is 6 characters (letters and digits), as shown by the game server."))
		}
		fmt.Print("  " + tr("Entre le code affiché par le serveur de jeu : ", "Enter the code shown by the game server: "))
		line, err := in.ReadString('\n')
		if err != nil {
			return false
		}
		code = line
	}
	o := check(server, code, consoleProgress{})
	fmt.Println()
	if o.Kind == "ok" {
		say("✓", o.Title)
		return true
	}
	say("✗", o.Title)
	for _, l := range o.Lines {
		fmt.Println("      " + l)
	}
	if o.Reason != "" {
		fmt.Println("      " + tr("Motif : ", "Reason: ") + o.Reason)
	}
	if o.Ends != "" {
		fmt.Println("      " + tr("Fin   : ", "Ends:   ") + o.Ends)
	}
	if o.Ref != "" {
		fmt.Println("      " + tr("Référence de ton PC : ", "Your PC reference: ") + o.Ref +
			tr(" (à donner au staff pour contester)", " (give it to the staff to appeal)"))
	}
	return false
}
