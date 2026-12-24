package main

// The taskbar icon: the temperature as a number, with a menu.

import (
	"errors"
	"os"
	"strings"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

const lhmPage = "https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases"

func ask(text string, buttons uint32) int32 {
	r, _ := windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr("Temp Monitor"),
		buttons|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
	return r
}

func cpuSetup(why cpuHelp) {
	text := "Windows has no built-in way for an app to read the CPU temperature. A free, open-source tool, " +
		"LibreHardwareMonitor, can read it, and Temp Monitor will show what it reports.\n\n" +
		"1. Download it, unzip it, then right-click LibreHardwareMonitor.exe and choose Run as administrator.\n" +
		"2. If it offers to install the PawnIO driver, accept.\n" +
		"3. In its Options menu, choose Remote Web Server, then Run.\n\n" +
		"The CPU temperature appears here within about 10 seconds.\n\nOpen the download page now?"
	if why == helpNoAdmin {
		text = "LibreHardwareMonitor is running but is not reporting a CPU temperature.\n\n" +
			"Close it, then right-click LibreHardwareMonitor.exe and choose Run as administrator. " +
			"If it offers to install the PawnIO driver, accept.\n\nOpen its download page?"
	}
	const yes = 6
	if ask(text, windows.MB_YESNO) == yes {
		windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(lhmPage), nil, nil, windows.SW_SHOWNORMAL)
	}
}

func runTray() {
	// A second copy would only add a second icon. Windows frees the name when this one quits.
	if _, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("TempMonitorRunning")); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		ask("Temp Monitor is already running. Look for the number next to the clock, or behind the ^ arrow there.", windows.MB_OK)
		return
	}
	systray.Run(func() {
		app := newApp()
		systray.SetIcon(trayIcon("–", ok))

		click := func(item *systray.MenuItem, do func()) {
			go func() {
				for range item.ClickedCh {
					do()
				}
			}()
		}
		rows, visible := map[string]*systray.MenuItem{}, map[string]bool{}
		for _, g := range groups {
			rows[g.ID] = systray.AddMenuItem(g.ID, "")
			rows[g.ID].Hide()
			click(rows[g.ID], app.showReport)
		}
		setup := systray.AddMenuItem("CPU: set up…", "")
		click(setup, func() { cpuSetup(app.view.Load().CPUHelp) })
		setup.Hide()
		setupVisible := false
		systray.AddSeparator()
		click(systray.AddMenuItem("All sensors…", ""), app.showReport)
		unit := systray.AddMenuItemCheckbox("Show in °F", "", app.fahrenheit.Load())
		click(unit, func() {
			if app.toggleFahrenheit() {
				unit.Check()
			} else {
				unit.Uncheck()
			}
		})
		systray.AddSeparator()
		click(systray.AddMenuItem("Quit Temp Monitor", ""), systray.Quit)

		if _, err := os.Stat(settingsFile()); err != nil {
			app.saveSettings()
			go ask("Temp Monitor is now running next to the clock.\n\n"+
				"If you don't see the number, click the ^ arrow there and drag it onto the taskbar.", windows.MB_OK)
		}

		var icon, tip string
		go app.run(func(v View) {
			if title := strings.TrimSuffix(v.Title, "°"); title+string(rune('0'+v.Level)) != icon {
				icon = title + string(rune('0'+v.Level))
				systray.SetIcon(trayIcon(title, v.Level))
			}
			if v.Tooltip != tip {
				tip = v.Tooltip
				systray.SetTooltip(tip)
			}
			for id, row := range rows {
				text, has := v.Rows[id]
				if has {
					row.SetTitle(text) // also shows a hidden row
				} else if visible[id] {
					row.Hide()
				}
				visible[id] = has
			}
			if need := v.CPUHelp != helpNone; need != setupVisible {
				if setupVisible = need; need {
					setup.Show()
				} else {
					setup.Hide()
				}
			}
		})
	}, nil)
}
