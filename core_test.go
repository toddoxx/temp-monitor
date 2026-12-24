package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

type fakeSource struct {
	reads [][]Reading
	i     int
	help  cpuHelp
}

func (f *fakeSource) Read() []Reading {
	r := f.reads[f.i]
	f.i++
	if r == nil {
		panic("sensor driver blew up")
	}
	return r
}
func (f *fakeSource) Problems() []string { return []string{"example problem"} }
func (f *fakeSource) CPUHelp() cpuHelp   { return f.help }

func TestView(t *testing.T) {
	m := newMonitor(&fakeSource{help: helpMissing, reads: [][]Reading{
		{{Group: "GPU", Name: "g", C: 48.6}, {Group: "SSD", Name: "d", C: 72}},
		{{Group: "CPU", Name: "core", C: 97}, {Group: "CPU", Name: "package", C: 64.4, Headline: true}, {Group: "GPU", Name: "g", C: 50}},
		nil,
	}})
	v := m.Sample(false)
	if v.Title != "49°" || v.Level != ok {
		t.Errorf("without a CPU reading the GPU leads: %+v", v)
	}
	if v.Rows["SSD"] != "SSD: 72°C (hot)" || v.Rows["CPU"] != "" || v.CPUHelp != helpMissing {
		t.Errorf("rows: %+v", v)
	}
	if v.Tooltip != "GPU 49°C, SSD 72°C" {
		t.Errorf("tooltip: %q", v.Tooltip)
	}
	v = m.Sample(true)
	if v.Title != "148°" || v.Rows["CPU"] != "CPU: 148°F" {
		t.Errorf("Fahrenheit: %+v", v)
	}
	r := m.Report(false)
	for _, s := range []string{"package", "example problem", "48.6", "50.0"} { // lowest and highest GPU
		if !strings.Contains(r, s) {
			t.Errorf("report lacks %q:\n%s", s, r)
		}
	}
	if v = m.Sample(false); v.Title != "–" || len(m.Report(false)) == 0 {
		t.Errorf("after a sensor failure: %+v", v)
	}
}

func TestLevels(t *testing.T) {
	for c, l := range map[float64]level{79: ok, 80: warm, 94: warm, 95: hot} {
		if got := levelOf("CPU", c); got != l {
			t.Errorf("CPU %v° = %v, want %v", c, got, l)
		}
	}
}

func TestTrayIcon(t *testing.T) {
	for _, s := range []string{"–", "7", "62", "104", "212"} {
		b := trayIcon(s, warm)
		if len(b) != 22+40+32*32*4+32*4 || !bytes.Equal(b[:6], []byte{0, 0, 1, 0, 1, 0}) {
			t.Fatalf("%q: bad .ico, %d bytes", s, len(b))
		}
		if h := binary.LittleEndian.Uint32(b[22+8:]); h != 64 {
			t.Errorf("bitmap height field = %d, want 64", h)
		}
	}
	if bytes.Equal(trayIcon("62", ok), trayIcon("63", ok)) || bytes.Equal(trayIcon("62", ok), trayIcon("62", hot)) {
		t.Error("icon does not change with the temperature or the level")
	}
}
