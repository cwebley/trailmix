//go:build darwin && cgo

package main

import "C"
import (
	"encoding/json"

	"github.com/cwebley/trailmix/internal/recorder"
)

var panel *recorder.Panel

//export PickerStart
func PickerStart() C.int {
	var err error
	panel, err = recorder.NewPanel()
	if err != nil {
		return 0
	}
	return 1
}

//export PickerRaise
func PickerRaise() C.int {
	if panel.Raise() {
		return 1
	}
	return 0
}

//export PickerAck
func PickerAck(key C.int) { panel.Acknowledge(key != 0) }

//export PickerReset
func PickerReset() { panel.Reset() }

//export PickerTick
func PickerTick() *C.char { data, _ := json.Marshal(panel.Tick()); return C.CString(string(data)) }

//export PickerOpen
func PickerOpen(id, revision *C.char) { panel.Open(C.GoString(id), C.GoString(revision)) }

func main() {}
