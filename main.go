package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

type settings struct {
	Fahrenheit bool `json:"fahrenheit"`
}

func settingsFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "Temp Monitor", "settings.json")
}

// App connects the sensors to the tray.
type App struct {
	mon        *Monitor
	fahrenheit atomic.Bool
	view       atomic.Pointer[View]
	wake       chan struct{}
}

func newApp() *App {
	a := &App{mon: newMonitor(newSource()), wake: make(chan struct{}, 1)}
	var s settings
	if b, err := os.ReadFile(settingsFile()); err == nil && json.Unmarshal(b, &s) == nil {
		a.fahrenheit.Store(s.Fahrenheit)
	}
	return a
}

// run samples forever, calling changed after each new view.
func (a *App) run(changed func(View)) {
	tick := time.NewTicker(sampleEvery)
	for {
		v := a.mon.Sample(a.fahrenheit.Load())
		a.view.Store(&v)
		changed(v)
		select {
		case <-tick.C:
		case <-a.wake:
		}
	}
}

func (a *App) saveSettings() {
	b, _ := json.Marshal(settings{Fahrenheit: a.fahrenheit.Load()})
	if os.MkdirAll(filepath.Dir(settingsFile()), 0o755) == nil {
		os.WriteFile(settingsFile(), b, 0o644)
	}
}

// toggleFahrenheit switches the unit, remembers it and refreshes at once.
func (a *App) toggleFahrenheit() bool {
	f := !a.fahrenheit.Load()
	a.fahrenheit.Store(f)
	a.saveSettings()
	select {
	case a.wake <- struct{}{}:
	default:
	}
	return f
}

// showReport writes the full sensor list to a text file and opens it.
func (a *App) showReport() {
	p := filepath.Join(os.TempDir(), "Temp Monitor sensors.txt")
	if os.WriteFile(p, []byte(a.mon.Report(a.fahrenheit.Load())), 0o644) == nil {
		openText(p)
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--report" { // for a terminal: print the sensors and quit
		a := newApp()
		a.mon.Sample(false)
		fmt.Print(a.mon.Report(a.fahrenheit.Load()))
		return
	}
	runTray()
}
