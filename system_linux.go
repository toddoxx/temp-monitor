package main

// Linux is only where the tests run; there is no Linux version of the app.

const lineEnd = "\n"

type noSource struct{}

func (noSource) Read() []Reading    { return nil }
func (noSource) Problems() []string { return []string{"Temp Monitor runs on macOS and Windows"} }
func (noSource) CPUHelp() cpuHelp   { return helpNone }

func newSource() Source { return noSource{} }
func openText(string)   {}
func runTray()          { panic("Temp Monitor runs on macOS and Windows") }
