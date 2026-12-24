# Temp Monitor

Shows this computer's temperature as a number in the Windows taskbar or the Mac
menu bar. Click it for CPU, GPU, SSD and battery; "All sensors…" lists every
sensor with its lowest and highest value since the app started.

- Windows 10 or later. The CPU temperature needs LibreHardwareMonitor running
  as administrator with Options > Remote Web Server > Run turned on.
- macOS 11 or later, Apple silicon or Intel.

`core.go` holds the temperatures that count as warm and hot. `./build.sh` builds
both apps into `dist/`; `go test .` (on Linux, with gcc) runs the sensor code
against stand-ins for the system libraries.
