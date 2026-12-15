//go:build darwin && cgo

// Private C bridge for the optional AppKit executable. Calls come from the
// main actor. The Go model owns all asynchronous operations.
package main

import "C"
import (
	"encoding/json"
	"github.com/cwebley/trailmix/internal/recorder"
)

var menu *recorder.Menu

//export TMStart
func TMStart(cli *C.char) C.int {
	var err error
	menu, err = recorder.NewMenu(C.GoString(cli))
	if err != nil {
		return 0
	}
	return 1
}

//export TMReset
func TMReset() { menu.Reset() }

//export TMTick
func TMTick(expand C.int) *C.char {
	data, _ := json.Marshal(menu.Tick(expand != 0))
	return C.CString(string(data))
}

//export TMStop
func TMStop(serial C.ulonglong) { menu.Stop(uint64(serial)) }

//export TMOpen
func TMOpen(id *C.char) { menu.Open(C.GoString(id)) }

func main() {}
