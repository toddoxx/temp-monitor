package main

import (
	"os/exec"

	"golang.org/x/sys/windows"
)

const lineEnd = "\r\n"

func newSource() Source {
	open := func(name string) uintptr {
		h, err := windows.LoadLibraryEx(name, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil {
			return 0 // the sensor code reports the functions it then cannot find
		}
		return uintptr(h)
	}
	return newWinSource(open("gdi32.dll"), open("kernel32.dll"), open("pdh.dll"), lhmURL)
}

func openText(path string) { exec.Command("notepad.exe", path).Start() }
