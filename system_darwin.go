package main

import (
	"os/exec"
	"runtime"

	"github.com/ebitengine/purego"
)

const lineEnd = "\n"

func newSource() Source {
	open := func(path string) uintptr {
		h, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return 0 // the sensor code reports the functions it then cannot find
		}
		return h
	}
	return newMacSource(
		open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"),
		open("/System/Library/Frameworks/IOKit.framework/IOKit"),
		open("/usr/lib/libSystem.B.dylib"),
		runtime.GOARCH == "arm64")
}

func openText(path string) { exec.Command("/usr/bin/open", "-t", path).Start() }
