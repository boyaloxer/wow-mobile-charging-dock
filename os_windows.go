// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

func wowPlaces() []string {
	return []string{`C:\Program Files (x86)`, `C:\Program Files`, `C:\Games`, `C:\`, `D:\`, `D:\Games`, `D:\Program Files (x86)`, `E:\`, `E:\Games`}
}

// a window of its own, by Edge, which every Windows has; else the browser
func openBrowser(u string) {
	fill := fillScreen()
	for _, p := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		edge := filepath.Join(p, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); p != "" && err == nil && exec.Command(edge, "--app="+u, "--start-maximized").Start() == nil {
			fill()
			return
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

// The window fills the screen when it opens. Edge listens to that wish only when it isn't running yet, so the new window is told by itself.
// After that it is the player's: made smaller, it stays small. Call it before; what it returns waits for the window, 10 seconds at most.
func fillScreen() func() {
	user := syscall.NewLazyDLL("user32.dll")
	enum, text, visible, show := user.NewProc("EnumWindows"), user.NewProc("GetWindowTextW"), user.NewProc("IsWindowVisible"), user.NewProc("ShowWindow")
	var found []uintptr
	each := syscall.NewCallback(func(w, _ uintptr) uintptr {
		var b [256]uint16
		n, _, _ := text.Call(w, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		if v, _, _ := visible.Call(w); v != 0 && syscall.UTF16ToString(b[:n]) == windowTitle {
			found = append(found, w)
		}
		return 1
	})
	look := func() []uintptr { found = nil; enum.Call(each, 0); return found }
	old := map[uintptr]bool{}
	for _, w := range look() {
		old[w] = true
	}
	return func() {
		for i := 0; i < 100; i++ {
			time.Sleep(100 * time.Millisecond)
			for _, w := range look() {
				if !old[w] {
					show.Call(w, 3) // SW_MAXIMIZE
					return
				}
			}
		}
	}
}

const windowTitle = "Charging Dock (WoW Mobile Companion App)" // as page.html has it

const canBoot = true

var canUpdate = true

const updateFile = "-Windows.zip"

const bootList, bootName = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "Charging Dock"

func reg(arg ...string) error {
	c := exec.Command("reg", arg...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Run()
}

func startsWithComputer() bool { return reg("query", bootList, "/v", bootName) == nil }

// before 0.16 it stood in that list under its older name: who wanted that still does
func keepBoot() {
	const was = "WoW Mobile Phone Charger"
	if reg("query", bootList, "/v", was) == nil && startWithComputer(true) == nil {
		reg("delete", bootList, "/v", was, "/f")
	}
}

func startWithComputer(on bool) error { // Windows' own list for this user
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !on {
		return reg("delete", bootList, "/v", bootName, "/f")
	}
	return reg("add", bootList, "/v", bootName, "/t", "REG_SZ", "/d", `"`+exe+`" -quiet`, "/f")
}

func standAlone() bool { return false }

func showFile(p string) { exec.Command("explorer", "/select,"+p).Start() }
