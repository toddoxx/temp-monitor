package main

// The menu bar item, built directly on AppKit.

import (
	"runtime"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() { runtime.LockOSThread() } // AppKit only works on the main thread

var sel = objc.RegisterName

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func nsString(s string) objc.ID { return class("NSString").Send(sel("stringWithUTF8String:"), s) }

func runTray() {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
		panic(err)
	}
	const accessory = 1 // in the menu bar only, no Dock icon
	nsApp := class("NSApplication").Send(sel("sharedApplication"))
	nsApp.Send(sel("setActivationPolicy:"), accessory)

	app := newApp()
	var refresh func()

	target, err := objc.RegisterClass("TempMonitorTarget", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("tick:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { refresh() }},
		{Cmd: sel("showSensors:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { go app.showReport() }},
		{Cmd: sel("toggleUnit:"), Fn: func(_ objc.ID, _ objc.SEL, item objc.ID) {
			state := 0
			if app.toggleFahrenheit() {
				state = 1
			}
			item.Send(sel("setState:"), state)
		}},
	})
	if err != nil {
		panic(err)
	}
	self := objc.ID(target).Send(sel("new"))

	menu := class("NSMenu").Send(sel("new"))
	add := func(title, action string, to objc.ID) objc.ID {
		item := class("NSMenuItem").Send(sel("alloc")).Send(sel("initWithTitle:action:keyEquivalent:"),
			nsString(title), sel(action), nsString(""))
		item.Send(sel("setTarget:"), to)
		menu.Send(sel("addItem:"), item)
		return item
	}
	line := func() { menu.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem"))) }

	rows := map[string]objc.ID{}
	for _, g := range groups {
		rows[g.ID] = add(g.ID, "showSensors:", self)
		rows[g.ID].Send(sel("setHidden:"), true)
	}
	none := add("Reading sensors…", "showSensors:", self)
	line()
	add("All sensors…", "showSensors:", self)
	unit := add("Show in °F", "toggleUnit:", self)
	if app.fahrenheit.Load() {
		unit.Send(sel("setState:"), 1)
	}
	line()
	add("Quit Temp Monitor", "terminate:", nsApp)

	const variableLength = -1.0
	item := class("NSStatusBar").Send(sel("systemStatusBar")).Send(sel("statusItemWithLength:"), variableLength)
	item.Send(sel("retain"))
	item.Send(sel("setMenu:"), menu)
	button := item.Send(sel("button"))
	button.Send(sel("setFont:"), class("NSFont").Send(sel("monospacedDigitSystemFontOfSize:weight:"), 0.0, 0.0))
	if img := class("NSImage").Send(sel("imageWithSystemSymbolName:accessibilityDescription:"),
		nsString("thermometer"), nsString("Temperature")); img != 0 {
		const imageLeft = 2
		button.Send(sel("setImage:"), img)
		button.Send(sel("setImagePosition:"), imageLeft)
	}
	button.Send(sel("setTitle:"), nsString("–"))

	// Sensors are read in the background; the timer shows each new view here,
	// on the main thread.
	var shown *View
	refresh = func() {
		v := app.view.Load()
		if v == nil || v == shown {
			return
		}
		shown = v
		pool := class("NSAutoreleasePool").Send(sel("new"))
		defer pool.Send(sel("drain"))
		title := v.Title
		if v.Level == hot {
			title = "⚠ " + title
		}
		button.Send(sel("setTitle:"), nsString(title))
		button.Send(sel("setToolTip:"), nsString(v.Tooltip))
		for id, row := range rows {
			text, has := v.Rows[id]
			row.Send(sel("setHidden:"), !has)
			if has {
				row.Send(sel("setTitle:"), nsString(text))
			}
		}
		none.Send(sel("setTitle:"), nsString("No temperature sensors found"))
		none.Send(sel("setHidden:"), len(v.Rows) > 0)
	}
	timer := class("NSTimer").Send(sel("timerWithTimeInterval:target:selector:userInfo:repeats:"),
		0.5, self, sel("tick:"), objc.ID(0), true)
	// "Common modes" keeps it running while the menu is open.
	class("NSRunLoop").Send(sel("mainRunLoop")).Send(sel("addTimer:forMode:"), timer, nsString("kCFRunLoopCommonModes"))

	go app.run(func(View) {})
	nsApp.Send(sel("run"))
}
