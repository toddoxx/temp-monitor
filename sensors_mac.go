//go:build darwin || linux

package main

// macOS has two places to read temperatures, neither of which needs admin rights:
//   - the SMC, a controller whose values have four-letter keys such as TC0P;
//   - the HID sensor service, for the battery and SSD on Apple silicon.
// Neither is documented by Apple. The calls and key names follow the open-source
// tools macmon and Stats. (Linux is in the build tag only so the tests can run.)

import (
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

type macSource struct {
	smc      *smc
	hid      *hid
	apple    bool
	problems []string
}

func newMacSource(cf, iokit, system uintptr, appleSilicon bool) *macSource {
	s := &macSource{apple: appleSilicon}
	var err error
	if e := attempt(func() { s.smc, err = openSMC(iokit, system) }); e != nil {
		err = e
	}
	if err != nil {
		s.problems = append(s.problems, "Mac system controller: "+err.Error())
	}
	if appleSilicon {
		if err := attempt(func() { s.hid = openHID(cf, iokit) }); err != nil {
			s.hid = nil
			s.problems = append(s.problems, "Mac sensor service: "+err.Error())
		}
	}
	return s
}

func (s *macSource) Problems() []string { return s.problems }
func (s *macSource) CPUHelp() cpuHelp   { return helpNone }

func (s *macSource) Read() []Reading {
	if s.apple {
		return uniqueNames(s.readApple())
	}
	return uniqueNames(s.readIntel())
}

func plausible(c float64) bool { return c > 0 && c <= 130 }

// die filters chip sensors: unused ones read a few degrees.
func die(c float64) bool { return c > 10 && c <= 130 }

func (s *macSource) readApple() []Reading {
	var cpu, gpu, rest []Reading
	if s.smc != nil {
		for _, k := range s.smc.keys {
			group := appleGroup(k)
			if group == "" {
				continue
			}
			if c, found := s.smc.read(k); found && die(c) {
				r := Reading{Group: group, Name: group + " sensor " + k, C: c}
				if group == "CPU" {
					cpu = append(cpu, r)
				} else {
					gpu = append(gpu, r)
				}
			}
		}
	}
	if s.hid != nil {
		var cpuHID, dieHID, gpuHID []Reading
		for _, h := range s.hid.read() {
			switch {
			case strings.HasPrefix(h.Name, "gas gauge battery"):
				rest = append(rest, Reading{Group: "Battery", Name: "Battery", C: h.C})
			case strings.HasPrefix(h.Name, "NAND"):
				rest = append(rest, Reading{Group: "SSD", Name: h.Name, C: h.C})
			case strings.HasPrefix(h.Name, "pACC MTR"), strings.HasPrefix(h.Name, "eACC MTR"):
				cpuHID = append(cpuHID, Reading{Group: "CPU", Name: h.Name, C: h.C})
			case strings.HasPrefix(h.Name, "PMU tdie"):
				dieHID = append(dieHID, Reading{Group: "CPU", Name: h.Name, C: h.C})
			case strings.HasPrefix(h.Name, "GPU MTR"):
				gpuHID = append(gpuHID, Reading{Group: "GPU", Name: h.Name, C: h.C})
			}
		}
		if len(cpu) == 0 { // no SMC: next best is the core sensors, then the whole chip
			if cpu = cpuHID; len(cpu) == 0 {
				cpu = dieHID
			}
		}
		if len(gpu) == 0 {
			gpu = gpuHID
		}
	}
	rs := append(withAverage("CPU", cpu), withAverage("GPU", gpu)...)
	return append(rs, rest...)
}

// appleGroup follows macmon: Tp, Te and Ts keys are the CPU's, except Ts*P,
// which does not follow its load; Tg keys are the GPU's.
func appleGroup(key string) string {
	switch {
	case strings.HasPrefix(key, "Tp"), strings.HasPrefix(key, "Te"),
		strings.HasPrefix(key, "Ts") && !strings.HasSuffix(key, "P"):
		return "CPU"
	case strings.HasPrefix(key, "Tg"):
		return "GPU"
	}
	return ""
}

// withAverage puts the group's average first, as its headline.
func withAverage(group string, rs []Reading) []Reading {
	if len(rs) == 0 {
		return nil
	}
	sum := 0.0
	for _, r := range rs {
		sum += r.C
	}
	return append([]Reading{{Group: group, Name: group + " average", C: sum / float64(len(rs)), Headline: true}}, rs...)
}

var intelKeys = []struct{ key, group, name string }{
	{"TCAD", "CPU", "CPU package"}, {"TC0F", "CPU", "CPU die, filtered"}, {"TC0E", "CPU", "CPU die, virtual"},
	{"TC0D", "CPU", "CPU die"}, {"TC0P", "CPU", "Near the CPU"}, {"TC0H", "CPU", "CPU heatsink"},
	{"TG0D", "GPU", "GPU die"}, {"TGDD", "GPU", "AMD Radeon"}, {"TCGC", "GPU", "Intel graphics"},
	{"TG0P", "GPU", "Near the GPU"}, {"TG0H", "GPU", "GPU heatsink"},
	{"TB0T", "Battery", "Battery"}, {"TB1T", "Battery", "Battery"}, {"TB2T", "Battery", "Battery"},
	{"TH0A", "SSD", "Drive"}, {"TH0B", "SSD", "Drive"}, {"TH0C", "SSD", "Drive"},
	{"Tm0P", "System", "Main board"},
}

var intelCore = regexp.MustCompile(`^TC[0-9][cC]$`)

func (s *macSource) readIntel() []Reading {
	if s.smc == nil {
		return nil
	}
	var cores, rs []Reading
	for _, k := range s.smc.keys {
		if intelCore.MatchString(k) {
			if c, found := s.smc.read(k); found && die(c) {
				cores = append(cores, Reading{Group: "CPU", Name: "CPU core " + k[2:3], C: c})
			}
		}
	}
	rs = withAverage("CPU", cores)
	lead := len(cores) == 0 // without core sensors, the first of the listed CPU sensors leads
	for _, k := range intelKeys {
		if c, found := s.smc.read(k.key); found && plausible(c) {
			r := Reading{Group: k.group, Name: k.name, C: c}
			if k.group == "CPU" && lead {
				r.Headline, lead = true, false
			}
			rs = append(rs, r)
		}
	}
	return rs
}

// --- SMC ---

type smcVersion struct {
	major, minor, build, reserved uint8
	release                       uint16
}
type smcLimits struct {
	version, length uint16
	cpu, gpu, mem   uint32
}
type smcInfo struct {
	size, kind uint32
	attributes uint8
}

// smcCall is the 80-byte block the SMC driver takes and returns.
type smcCall struct {
	key                  uint32
	version              smcVersion
	limits               smcLimits
	info                 smcInfo
	result, status, data uint8
	data32               uint32
	bytes                [32]byte
}

const (
	smcReadValue = 5
	smcKeyAt     = 8
	smcKeyInfo   = 9
)

type smc struct {
	conn uint32
	call func(conn, selector uint32, in *smcCall, inSize uintptr, out *smcCall, outSize *uintptr) int32
	keys []string // every key that starts with T
	info map[string]smcInfo
}

func fourCC(s string) uint32 { return binary.BigEndian.Uint32([]byte(s)) }

func openSMC(iokit, system uintptr) (*smc, error) {
	var (
		matching func(name string) uintptr
		services func(port uint32, matching uintptr, iter *uint32) int32
		next     func(iter uint32) uint32
		nameOf   func(entry uint32, name *byte) int32
		release  func(obj uint32) int32
		open     func(service, task, kind uint32, conn *uint32) int32
	)
	s := &smc{info: map[string]smcInfo{}}
	purego.RegisterLibFunc(&matching, iokit, "IOServiceMatching")
	purego.RegisterLibFunc(&services, iokit, "IOServiceGetMatchingServices")
	purego.RegisterLibFunc(&next, iokit, "IOIteratorNext")
	purego.RegisterLibFunc(&nameOf, iokit, "IORegistryEntryGetName")
	purego.RegisterLibFunc(&release, iokit, "IOObjectRelease")
	purego.RegisterLibFunc(&open, iokit, "IOServiceOpen")
	purego.RegisterLibFunc(&s.call, iokit, "IOConnectCallStructMethod")
	task, err := purego.Dlsym(system, "mach_task_self_")
	if err != nil {
		return nil, err
	}

	var iter uint32
	if rc := services(0, matching("AppleSMC"), &iter); rc != 0 {
		return nil, fmt.Errorf("not found (%#x)", uint32(rc))
	}
	defer release(iter)
	// Apple silicon has several matches; the one that answers is AppleSMCKeysEndpoint.
	var device uint32
	for d := next(iter); d != 0; d = next(iter) {
		var buf [128]byte
		nameOf(d, &buf[0])
		if device == 0 || cString(buf[:]) == "AppleSMCKeysEndpoint" {
			if device != 0 {
				release(device)
			}
			device = d
		} else {
			release(d)
		}
	}
	if device == 0 {
		return nil, fmt.Errorf("not found")
	}
	defer release(device)
	if rc := open(device, **(**uint32)(unsafe.Pointer(&task)), 0, &s.conn); rc != 0 {
		return nil, fmt.Errorf("could not open it (%#x)", uint32(rc))
	}
	s.listKeys()
	if len(s.keys) == 0 {
		return nil, fmt.Errorf("it lists no temperature sensors")
	}
	return s, nil
}

func cString(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func (s *smc) do(in smcCall) (smcCall, bool) {
	var out smcCall
	size := unsafe.Sizeof(out)
	rc := s.call(s.conn, 2, &in, unsafe.Sizeof(in), &out, &size)
	return out, rc == 0 && out.result == 0
}

func (s *smc) listKeys() {
	raw, found := s.raw("#KEY")
	if !found || len(raw) < 4 {
		return
	}
	for i := uint32(0); i < min(binary.BigEndian.Uint32(raw), 10000); i++ {
		if out, good := s.do(smcCall{data: smcKeyAt, data32: i}); good && out.key>>24 == 'T' {
			s.keys = append(s.keys, string(binary.BigEndian.AppendUint32(nil, out.key)))
		}
	}
	sort.Strings(s.keys)
}

func (s *smc) raw(key string) ([]byte, bool) {
	info, known := s.info[key]
	if !known {
		if out, good := s.do(smcCall{key: fourCC(key), data: smcKeyInfo}); good {
			info = out.info
		}
		s.info[key] = info // a key this Mac lacks is remembered as size 0
	}
	if info.size == 0 || info.size > 32 {
		return nil, false
	}
	out, good := s.do(smcCall{key: fourCC(key), info: info, data: smcReadValue})
	return out.bytes[:info.size], good
}

func (s *smc) read(key string) (float64, bool) {
	b, found := s.raw(key)
	if !found {
		return 0, false
	}
	switch kind := s.info[key].kind; {
	case kind == fourCC("flt ") && len(b) == 4:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), true
	case kind == fourCC("sp78") && len(b) == 2:
		return float64(int16(binary.BigEndian.Uint16(b))) / 256, true
	}
	return 0, false
}

// --- HID sensor service ---

const (
	cfUTF8       = 0x08000100
	cfInt32      = 3
	hidTempEvent = 15
)

type hid struct {
	matching, product uintptr

	release      func(uintptr)
	getCString   func(str uintptr, buf *byte, size int64, encoding uint32) bool
	count        func(array uintptr) int64
	at           func(array uintptr, i int64) uintptr
	createClient func(allocator uintptr) uintptr
	setMatching  func(client, matching uintptr) int32
	copyServices func(client uintptr) uintptr
	copyProperty func(service, key uintptr) uintptr
	copyEvent    func(service uintptr, kind int64, options int32, timestamp int64) uintptr
	floatValue   func(event uintptr, field int32) float64
}

func openHID(cf, iokit uintptr) *hid {
	h := &hid{}
	var (
		str    func(allocator uintptr, s string, encoding uint32) uintptr
		number func(allocator uintptr, kind int64, value *int32) uintptr
		dict   func(allocator uintptr, keys, values *uintptr, n int64, keyCalls, valueCalls uintptr) uintptr
	)
	purego.RegisterLibFunc(&str, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&number, cf, "CFNumberCreate")
	purego.RegisterLibFunc(&dict, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&h.release, cf, "CFRelease")
	purego.RegisterLibFunc(&h.getCString, cf, "CFStringGetCString")
	purego.RegisterLibFunc(&h.count, cf, "CFArrayGetCount")
	purego.RegisterLibFunc(&h.at, cf, "CFArrayGetValueAtIndex")
	purego.RegisterLibFunc(&h.createClient, iokit, "IOHIDEventSystemClientCreate")
	purego.RegisterLibFunc(&h.setMatching, iokit, "IOHIDEventSystemClientSetMatching")
	purego.RegisterLibFunc(&h.copyServices, iokit, "IOHIDEventSystemClientCopyServices")
	purego.RegisterLibFunc(&h.copyProperty, iokit, "IOHIDServiceClientCopyProperty")
	purego.RegisterLibFunc(&h.copyEvent, iokit, "IOHIDServiceClientCopyEvent")
	purego.RegisterLibFunc(&h.floatValue, iokit, "IOHIDEventGetFloatValue")
	keyCalls, err := purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
	if err != nil {
		panic(err)
	}
	valueCalls, err := purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
	if err != nil {
		panic(err)
	}
	page, usage := int32(0xff00), int32(5) // Apple's vendor page, temperature sensors
	keys := [2]uintptr{str(0, "PrimaryUsagePage", cfUTF8), str(0, "PrimaryUsage", cfUTF8)}
	values := [2]uintptr{number(0, cfInt32, &page), number(0, cfInt32, &usage)}
	h.matching = dict(0, &keys[0], &values[0], 2, keyCalls, valueCalls)
	h.product = str(0, "Product", cfUTF8)
	return h
}

func (h *hid) read() (rs []Reading) {
	client := h.createClient(0)
	if client == 0 {
		return nil
	}
	defer h.release(client)
	h.setMatching(client, h.matching)
	services := h.copyServices(client)
	if services == 0 {
		return nil
	}
	defer h.release(services)
	for i := int64(0); i < h.count(services); i++ {
		service := h.at(services, i)
		if service == 0 {
			continue
		}
		event := h.copyEvent(service, hidTempEvent, 0, 0)
		if event == 0 {
			continue
		}
		c := h.floatValue(event, hidTempEvent<<16)
		h.release(event)
		name := h.copyProperty(service, h.product)
		if name == 0 {
			continue
		}
		var buf [128]byte
		good := h.getCString(name, &buf[0], int64(len(buf)), cfUTF8)
		h.release(name)
		if good && plausible(c) {
			rs = append(rs, Reading{Name: cString(buf[:]), C: c})
		}
	}
	return rs
}
