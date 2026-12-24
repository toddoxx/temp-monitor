// Temp Monitor shows this computer's temperature in the Windows taskbar or the
// Mac menu bar. This file holds everything the two versions share.
package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const sampleEvery = 2 * time.Second

type level int

const (
	ok level = iota
	warm
	hot
)

// groups lists the parts shown, in order, with the °C at which each counts as
// warm and as hot. Change the numbers here to suit your machine.
var groups = []struct {
	ID        string
	Warm, Hot float64
}{
	{"CPU", 80, 95},
	{"GPU", 80, 90},
	{"SSD", 60, 70},
	{"Battery", 40, 45},
	{"System", 70, 85},
}

// Reading is one sensor's value in °C. Headline marks the sensor that stands
// for its whole group, such as "CPU Package".
type Reading struct {
	Group, Name string
	C           float64
	Headline    bool
}

// cpuHelp says why there is no CPU temperature, when the user can fix it.
type cpuHelp int

const (
	helpNone    cpuHelp = iota
	helpMissing         // LibreHardwareMonitor is not running or its web server is off
	helpNoAdmin         // it is running but cannot read the CPU
)

// Source reads the sensors of one operating system.
type Source interface {
	Read() []Reading
	Problems() []string
	CPUHelp() cpuHelp
}

// headline is the group's headline sensor, or its hottest one if none is marked.
func headline(rs []Reading, group string) (float64, bool) {
	best, marked, found := 0.0, false, false
	for _, r := range rs {
		if r.Group != group || (marked && !r.Headline) {
			continue
		}
		if !found || (r.Headline && !marked) || r.C > best {
			best = r.C
		}
		found, marked = true, marked || r.Headline
	}
	return best, found
}

func levelOf(group string, c float64) level {
	for _, g := range groups {
		if g.ID == group {
			switch {
			case c >= g.Hot:
				return hot
			case c >= g.Warm:
				return warm
			}
		}
	}
	return ok
}

func toUnit(c float64, fahrenheit bool) (float64, string) {
	if fahrenheit {
		return c*9/5 + 32, "°F"
	}
	return c, "°C"
}

// View is what the taskbar or menu bar shows right now.
type View struct {
	Title   string            // "62°"
	Level   level             // of the temperature in Title
	Rows    map[string]string // group to menu text; no entry means no sensor
	Tooltip string
	CPUHelp cpuHelp
}

type seen struct {
	Reading
	low, high float64
	current   bool
}

// Monitor keeps the latest readings and each sensor's lowest and highest.
type Monitor struct {
	src     Source
	started time.Time

	mu      sync.Mutex
	sensors map[string]*seen
	order   []string
	crash   string
}

func newMonitor(src Source) *Monitor {
	return &Monitor{src: src, started: time.Now(), sensors: map[string]*seen{}}
}

func (m *Monitor) read() (rs []Reading) {
	defer func() {
		if p := recover(); p != nil {
			rs, m.crash = nil, fmt.Sprint("reading the sensors failed: ", p)
		}
	}()
	return m.src.Read()
}

// Sample reads every sensor and returns what to show.
func (m *Monitor) Sample(fahrenheit bool) View {
	m.mu.Lock()
	defer m.mu.Unlock()
	rs := m.read()
	for _, s := range m.sensors {
		s.current = false
	}
	for _, r := range rs {
		key := r.Group + "/" + r.Name
		s := m.sensors[key]
		if s == nil {
			s = &seen{low: r.C, high: r.C}
			m.sensors[key] = s
			m.order = append(m.order, key)
		}
		s.Reading, s.current = r, true
		s.low, s.high = math.Min(s.low, r.C), math.Max(s.high, r.C)
	}

	v := View{Title: "–", Rows: map[string]string{}, CPUHelp: m.src.CPUHelp()}
	var tips []string
	for _, g := range groups {
		c, found := headline(rs, g.ID)
		if !found {
			continue
		}
		n, unit := toUnit(c, fahrenheit)
		l := levelOf(g.ID, c)
		text := fmt.Sprintf("%.0f%s", n, unit)
		tips = append(tips, g.ID+" "+text)
		if v.Title == "–" { // the first group with a sensor leads: the CPU, if it has one
			v.Title, v.Level = fmt.Sprintf("%.0f°", n), l
		}
		v.Rows[g.ID] = g.ID + ": " + text + []string{"", " (warm)", " (hot)"}[l]
	}
	v.Tooltip = strings.Join(tips, ", ")
	if v.Tooltip == "" {
		v.Tooltip = "No temperature sensors found"
	}
	return v
}

// Report lists every sensor, for the "All sensors" menu item.
func (m *Monitor) Report(fahrenheit bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, unit := toUnit(0, fahrenheit)
	host, _ := os.Hostname()
	var b strings.Builder
	fmt.Fprintf(&b, "Temp Monitor on %s (%s %s)\n%s, readings since %s\n\n", host, runtime.GOOS, runtime.GOARCH,
		time.Now().Format("2 Jan 2006 15:04:05"), m.started.Format("15:04:05"))
	fmt.Fprintf(&b, "%-8s  %-44s %8s %8s %8s\n", "", "Sensor, in "+unit, "Now", "Lowest", "Highest")
	rank := map[string]int{}
	for i, g := range groups {
		rank[g.ID] = i
	}
	keys := append([]string(nil), m.order...)
	sort.SliceStable(keys, func(i, j int) bool { return rank[m.sensors[keys[i]].Group] < rank[m.sensors[keys[j]].Group] })
	for _, k := range keys {
		s, now := m.sensors[k], "-"
		if n, _ := toUnit(s.C, fahrenheit); s.current {
			now = fmt.Sprintf("%.1f", n)
		}
		low, _ := toUnit(s.low, fahrenheit)
		high, _ := toUnit(s.high, fahrenheit)
		fmt.Fprintf(&b, "%-8s  %-44s %8s %8.1f %8.1f\n", s.Group, s.Name, now, low, high)
	}
	if len(keys) == 0 {
		b.WriteString("No temperature sensors found.\n")
	}
	notes := m.src.Problems()
	if m.crash != "" {
		notes = append(notes[:len(notes):len(notes)], m.crash)
	}
	if len(notes) > 0 {
		b.WriteString("\nCould not read:\n  " + strings.Join(notes, "\n  ") + "\n")
	}
	return strings.ReplaceAll(b.String(), "\n", lineEnd)
}

// uniqueNames numbers sensors that share a name: "Battery", "Battery 2".
func uniqueNames(rs []Reading) []Reading {
	n := map[string]int{}
	for i := range rs {
		key := rs[i].Group + "/" + rs[i].Name
		if n[key]++; n[key] > 1 {
			rs[i].Name = fmt.Sprintf("%s %d", rs[i].Name, n[key])
		}
	}
	return rs
}

// attempt runs f and turns a panic, such as a system function that this
// version of the OS lacks, into an error.
func attempt(f func()) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	f()
	return nil
}
