//go:build windows || linux

package main

// Windows lets any app read the graphics card (the figure Task Manager shows),
// NVMe drives and the main board's thermal zones. It has no such call for the
// CPU: that takes a hardware driver, which LibreHardwareMonitor supplies. When
// that is running with its web server on, its readings are used first.
// (Linux is in the build tag only so the tests can run.)

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
)

const lhmURL = "http://127.0.0.1:8085/data.json"

type winSource struct {
	parts    []func() []Reading
	problems []string
	help     cpuHelp
	url      string
	client   http.Client
	lhmRetry time.Time
}

func newWinSource(gdi32, kernel32, pdh uintptr, lhm string) *winSource {
	s := &winSource{url: lhm, client: http.Client{
		Timeout:   800 * time.Millisecond,
		Transport: &http.Transport{Proxy: nil}, // it is on this computer: never through a proxy
	}}
	for _, p := range []struct {
		name string
		open func() (func() []Reading, error)
	}{
		{"graphics card", func() (func() []Reading, error) { return openGPU(gdi32), nil }},
		{"drives", func() (func() []Reading, error) { return openDrives(kernel32), nil }},
		{"thermal zones", func() (func() []Reading, error) { return openZones(pdh) }},
	} {
		var read func() []Reading
		var err error
		if e := attempt(func() { read, err = p.open() }); e != nil {
			err = e
		}
		if err != nil {
			s.problems = append(s.problems, p.name+": "+err.Error())
			continue
		}
		s.parts = append(s.parts, read)
	}
	return s
}

func (s *winSource) Problems() []string { return s.problems }
func (s *winSource) CPUHelp() cpuHelp   { return s.help }

func (s *winSource) Read() []Reading {
	rs := s.readLHM()
	fromLHM, has := len(rs) > 0, map[string]bool{}
	for _, r := range rs {
		has[r.Group] = true
	}
	for _, part := range s.parts {
		for _, r := range part() {
			if !has[r.Group] {
				rs = append(rs, r)
			}
		}
	}
	switch {
	case has["CPU"]:
		s.help = helpNone
	case fromLHM:
		s.help = helpNoAdmin
	default:
		s.help = helpMissing
	}
	return uniqueNames(rs)
}

// --- LibreHardwareMonitor ---

func (s *winSource) readLHM() []Reading {
	if time.Now().Before(s.lhmRetry) {
		return nil
	}
	resp, err := s.client.Get(s.url)
	if err == nil {
		defer resp.Body.Close()
		var body []byte
		if body, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20)); err == nil {
			var rs []Reading
			if rs, err = parseLHM(body); err == nil {
				return rs
			}
		}
	}
	s.lhmRetry = time.Now().Add(10 * time.Second) // not running: look again later
	return nil
}

type lhmNode struct {
	Text, SensorID, HardwareID, Type, Value string
	RawValue                                any
	Children                                []lhmNode
}

var (
	lhmLimit = regexp.MustCompile(`(?i)distance to tjmax|limit|resolution|warning|critical`)
	lhmMain  = regexp.MustCompile(`(?i)^(cpu package|core \(tctl(/tdie)?\)|core \(tdie\)|gpu core|composite( temperature)?)$`)
	number   = regexp.MustCompile(`-?\d+(?:[.,]\d+)?`)
)

func parseLHM(body []byte) ([]Reading, error) {
	var root lhmNode
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	var rs []Reading
	var walk func(n lhmNode, hardware string)
	walk = func(n lhmNode, hardware string) {
		if n.HardwareID != "" {
			hardware = n.Text
		}
		if n.Type == "Temperature" && n.SensorID != "" && !lhmLimit.MatchString(n.Text) {
			if c, found := n.celsius(); found && c > 0 && c <= 150 {
				rs = append(rs, Reading{Group: lhmGroup(n.SensorID), Name: strings.TrimPrefix(hardware+", "+n.Text, ", "),
					C: c, Headline: lhmMain.MatchString(n.Text)})
			}
		}
		for _, child := range n.Children {
			walk(child, hardware)
		}
	}
	walk(root, "")
	return rs, nil
}

func (n lhmNode) celsius() (float64, bool) {
	switch raw := n.RawValue.(type) {
	case float64:
		return raw, true
	case string: // "NaN": the sensor has no value
		return 0, false
	}
	// Older versions send only the text, in the unit and number format it displays.
	c, err := strconv.ParseFloat(strings.Replace(number.FindString(n.Value), ",", ".", 1), 64)
	if strings.Contains(n.Value, "°F") {
		c = (c - 32) * 5 / 9
	}
	return c, err == nil
}

func lhmGroup(id string) string {
	kind := strings.Split(strings.TrimPrefix(id, "/"), "/")[0]
	switch {
	case strings.Contains(kind, "gpu"):
		return "GPU"
	case strings.Contains(kind, "cpu"):
		return "CPU"
	case strings.Contains(kind, "battery"):
		return "Battery"
	case kind == "nvme", kind == "hdd", kind == "ssd", kind == "ata", kind == "storage":
		return "SSD"
	}
	return "System"
}

// --- Graphics card ---

type gpuAdapter struct {
	handle, luidLow uint32
	luidHigh        int32
	sources         uint32
	precise         int32
}
type gpuList struct {
	n        uint32
	adapters *gpuAdapter
}
type gpuQuery struct {
	handle uint32
	kind   int32
	data   unsafe.Pointer
	size   uint32
}
type gpuNames struct{ adapter, bios, dac, chip [260]uint16 }
type gpuPerf struct {
	index                                           uint32
	memFreq, maxFreq, maxFreqOC, memBytes, pciBytes uint64
	fan, power, tenths                              uint32
	override                                        uint8
}

func openGPU(gdi32 uintptr) func() []Reading {
	var (
		enum  func(*gpuList) int32
		query func(*gpuQuery) int32
		close func(*uint32) int32
	)
	purego.RegisterLibFunc(&enum, gdi32, "D3DKMTEnumAdapters2")
	purego.RegisterLibFunc(&query, gdi32, "D3DKMTQueryAdapterInfo")
	purego.RegisterLibFunc(&close, gdi32, "D3DKMTCloseAdapter")
	return func() (rs []Reading) {
		var adapters [32]gpuAdapter
		var count gpuList
		if enum(&count) != 0 || count.n == 0 || int(count.n) > len(adapters) {
			return nil
		}
		list := gpuList{uint32(len(adapters)), &adapters[0]}
		if enum(&list) != 0 {
			return nil
		}
		for i := range adapters[:list.n] {
			h := adapters[i].handle
			var perf gpuPerf
			var names gpuNames
			if query(&gpuQuery{h, 62, unsafe.Pointer(&perf), uint32(unsafe.Sizeof(perf))}) == 0 &&
				perf.tenths > 0 && perf.tenths < 1500 {
				name := "Graphics card"
				if query(&gpuQuery{h, 8, unsafe.Pointer(&names), uint32(unsafe.Sizeof(names))}) == 0 && names.adapter[0] != 0 {
					name = wide(names.adapter[:])
				}
				rs = append(rs, Reading{Group: "GPU", Name: name, C: float64(perf.tenths) / 10})
			}
			close(&h)
		}
		return rs
	}
}

// wide decodes a zero-terminated UTF-16 string.
func wide(s []uint16) string {
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	return string(utf16.Decode(s))
}

func widePtr(s string) *uint16 { return &append(utf16.Encode([]rune(s)), 0)[0] }

// --- Drives ---

func openDrives(kernel32 uintptr) func() []Reading {
	var (
		create func(path *uint16, access, share uint32, security uintptr, disposition, flags uint32, template uintptr) uintptr
		ioctl  func(h uintptr, code uint32, in *[3]uint32, inSize uint32, out *byte, outSize uint32, returned *uint32, overlapped uintptr) int32
		close  func(h uintptr) int32
	)
	purego.RegisterLibFunc(&create, kernel32, "CreateFileW")
	purego.RegisterLibFunc(&ioctl, kernel32, "DeviceIoControl")
	purego.RegisterLibFunc(&close, kernel32, "CloseHandle")
	return func() (rs []Reading) {
		for i := 0; i < 16; i++ {
			// Access 0 asks only about the device, so it needs no admin rights.
			h := create(widePtr(fmt.Sprintf(`\\.\PhysicalDrive%d`, i)), 0, 3, 0, 3, 0, 0)
			if h == ^uintptr(0) {
				continue
			}
			query := func(property uint32) []byte {
				buf, n := make([]byte, 4096), uint32(0)
				in := [3]uint32{property}
				if ioctl(h, 0x2D1400, &in, 12, &buf[0], uint32(len(buf)), &n, 0) == 0 {
					return nil
				}
				return buf[:min(int(n), len(buf))]
			}
			c, found := driveTemp(query(52)) // the drive's own sensor
			if !found {
				c, found = driveTemp(query(51)) // or its controller's
			}
			if found {
				rs = append(rs, Reading{Group: "SSD", Name: driveName(query(0), i), C: c})
			}
			close(h)
		}
		return rs
	}
}

// driveTemp reads the first valid entry of a STORAGE_TEMPERATURE_DATA_DESCRIPTOR.
func driveTemp(b []byte) (float64, bool) {
	const header, entry = 24, 16
	if len(b) < header {
		return 0, false
	}
	for i := 0; i < int(binary.LittleEndian.Uint16(b[12:])); i++ {
		at := header + i*entry
		if at+entry > len(b) {
			break
		}
		if c := int16(binary.LittleEndian.Uint16(b[at+2:])); c > 0 && c < 120 {
			return float64(c), true
		}
	}
	return 0, false
}

func driveName(b []byte, i int) string {
	if len(b) >= 20 {
		if at := int(binary.LittleEndian.Uint32(b[16:])); at > 0 && at < len(b) {
			if s, _, _ := strings.Cut(string(b[at:]), "\x00"); strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return fmt.Sprintf("Drive %d", i)
}

// --- Main board thermal zones ---

type zoneItem struct {
	name   *uint16
	status uint32
	value  float64
}

func openZones(pdh uintptr) (func() []Reading, error) {
	var (
		open    func(source, user uintptr, query *uintptr) uint32
		add     func(query uintptr, path *uint16, user uintptr, counter *uintptr) uint32
		collect func(query uintptr) uint32
		values  func(counter uintptr, format uint32, size, count *uint32, items unsafe.Pointer) uint32
	)
	purego.RegisterLibFunc(&open, pdh, "PdhOpenQueryW")
	purego.RegisterLibFunc(&add, pdh, "PdhAddEnglishCounterW")
	purego.RegisterLibFunc(&collect, pdh, "PdhCollectQueryData")
	purego.RegisterLibFunc(&values, pdh, "PdhGetFormattedCounterArrayW")
	var query, counter uintptr
	if rc := open(0, 0, &query); rc != 0 {
		return nil, fmt.Errorf("could not open them (%#x)", rc)
	}
	if rc := add(query, widePtr(`\Thermal Zone Information(*)\High Precision Temperature`), 0, &counter); rc != 0 {
		return nil, fmt.Errorf("this PC reports none (%#x)", rc)
	}
	return func() (rs []Reading) {
		const asDouble, moreData = 0x200, 0x800007D2
		var size, count uint32
		if collect(query) != 0 || values(counter, asDouble, &size, &count, nil) != moreData || size == 0 {
			return nil
		}
		buf := make([]uint64, size/8+1)
		if values(counter, asDouble, &size, &count, unsafe.Pointer(&buf[0])) != 0 {
			return nil
		}
		for _, it := range unsafe.Slice((*zoneItem)(unsafe.Pointer(&buf[0])), count) {
			c := it.value/10 - 273.15 // tenths of a kelvin
			if it.status > 1 || it.name == nil || c <= 0 || c > 130 {
				continue
			}
			name := wide(unsafe.Slice(it.name, 260))
			rs = append(rs, Reading{Group: "System", Name: "Thermal zone " + name[strings.LastIndexAny(name, `.\`)+1:], C: c})
		}
		return rs
	}, nil
}
