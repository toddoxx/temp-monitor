//go:build linux

package main

// The Mac and Windows sensor code runs here against small C stand-ins for the
// system libraries (testdata/*.c), which abort on a wrong argument or struct size.

import (
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

func stub(t *testing.T, name string) uintptr {
	t.Helper()
	so := filepath.Join(t.TempDir(), name+".so")
	if out, err := exec.Command("gcc", "-shared", "-fPIC", "-o", so, "testdata/"+name+".c", "-lm").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	h, err := purego.Dlopen(so, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func cint(t *testing.T, h uintptr, name string) *int32 {
	t.Helper()
	p, err := purego.Dlsym(h, name)
	if err != nil {
		t.Fatal(err)
	}
	return *(**int32)(unsafe.Pointer(&p))
}

func want(t *testing.T, rs []Reading, group string, c float64) {
	t.Helper()
	got, ok := headline(rs, group)
	if !ok || math.Abs(got-c) > 0.01 {
		t.Errorf("%s = %v (found %v), want %v; all: %+v", group, got, ok, c, rs)
	}
}

func noDuplicates(t *testing.T, rs []Reading) {
	t.Helper()
	seen := map[string]bool{}
	for _, r := range rs {
		if seen[r.Group+r.Name] {
			t.Errorf("duplicate sensor %s/%s", r.Group, r.Name)
		}
		seen[r.Group+r.Name] = true
	}
}

func TestAppleSilicon(t *testing.T) {
	h := stub(t, "fake_mac")
	s := newMacSource(h, h, h, true)
	live := cint(t, h, "live")
	before := *live
	var rs []Reading
	for i := 0; i < 3; i++ {
		rs = s.Read()
	}
	if *live != before {
		t.Errorf("leaked %d system objects in 3 readings", *live-before)
	}
	want(t, rs, "CPU", 55) // mean of Tp01 and Te05; TsAP and the 1.5° reading don't count
	want(t, rs, "GPU", 45)
	want(t, rs, "Battery", 31.2)
	want(t, rs, "SSD", 38.4)
	noDuplicates(t, rs)
	if p := s.Problems(); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

func TestIntelMac(t *testing.T) {
	h := stub(t, "fake_mac")
	*cint(t, h, "intel") = 1
	rs := newMacSource(h, h, h, false).Read()
	want(t, rs, "CPU", 62) // mean of the cores
	want(t, rs, "GPU", 58)
	want(t, rs, "Battery", 30.25)
	for _, r := range rs {
		if r.C == 44 {
			t.Error("Tp0P is a power board on Intel Macs, not a CPU sensor")
		}
	}
}

func TestWindowsBuiltIn(t *testing.T) {
	h := stub(t, "fake_win")
	s := newWinSource(h, h, h, "http://127.0.0.1:9/data.json")
	var rs []Reading
	for i := 0; i < 3; i++ {
		rs = s.Read()
	}
	want(t, rs, "GPU", 48.7)
	want(t, rs, "SSD", 41)
	want(t, rs, "System", 50)
	if len(rs) != 3 || rs[0].Name != "NVIDIA GeForce RTX 4070" {
		t.Errorf("readings: %+v", rs)
	}
	if a, f := *cint(t, h, "open_adapters"), *cint(t, h, "open_handles"); a != 0 || f != 0 {
		t.Errorf("left open: %d adapters, %d drives", a, f)
	}
	if s.CPUHelp() != helpMissing {
		t.Errorf("CPUHelp = %v", s.CPUHelp())
	}
}

func TestLibreHardwareMonitor(t *testing.T) {
	body, _ := os.ReadFile("testdata/lhm.json")
	rs, err := parseLHM(body)
	if err != nil {
		t.Fatal(err)
	}
	want(t, rs, "CPU", 62.5)
	want(t, rs, "GPU", 45) // 113 °F
	want(t, rs, "SSD", 41)
	if _, ok := headline(rs, "System"); ok {
		t.Error("a NaN reading got through")
	}
	for _, r := range rs {
		if r.C == 99 || r.C == 85 {
			t.Errorf("limit reported as a temperature: %+v", r)
		}
	}

	h := stub(t, "fake_win")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(body) }))
	s := newWinSource(h, h, h, srv.URL)
	rs = s.Read()
	want(t, rs, "CPU", 62.5)
	want(t, rs, "System", 50) // gap filled from Windows itself
	noDuplicates(t, rs)
	if s.CPUHelp() != helpNone {
		t.Errorf("CPUHelp = %v", s.CPUHelp())
	}
	n := 0
	for _, r := range rs {
		if r.Group == "GPU" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d GPU readings, want only the helper's 2", n)
	}

	srv.Close() // helper quits: fall back, and pick it up again later
	rs = s.Read()
	want(t, rs, "GPU", 48.7)
	if s.CPUHelp() != helpMissing {
		t.Errorf("CPUHelp = %v", s.CPUHelp())
	}
	if d := time.Until(s.lhmRetry); d <= 0 || d > 15*time.Second {
		t.Errorf("next try in %v", d)
	}
}

func TestHelperRunningWithoutAdmin(t *testing.T) {
	h := stub(t, "fake_win")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"Children":[{"Text":"GPU Core","SensorId":"/gpu-nvidia/0/temperature/0","Type":"Temperature","RawValue":40}]}`))
	}))
	defer srv.Close()
	s := newWinSource(h, h, h, srv.URL)
	s.Read()
	if s.CPUHelp() != helpNoAdmin {
		t.Errorf("CPUHelp = %v", s.CPUHelp())
	}
}

func TestMissingSystemFunctionsAreReportedNotFatal(t *testing.T) {
	h := stub(t, "fake_mac") // has none of the Windows functions
	s := newWinSource(h, h, h, "http://127.0.0.1:9/")
	if rs := s.Read(); len(rs) != 0 {
		t.Errorf("readings: %+v", rs)
	}
	if len(s.Problems()) != 3 {
		t.Errorf("problems: %v", s.Problems())
	}
}
