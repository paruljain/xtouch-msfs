package main

import (
	"fmt"
	"log"
	"strings"
	"syscall"
	"unsafe"
)

var winmm = syscall.NewLazyDLL("winmm.dll")

type midiMessage struct{ status, data1, data2 byte }
type midiInput struct {
	handle   uintptr
	messages chan midiMessage
}
type midiOutput struct{ handle uintptr }

type midiCaps struct {
	manufacturer uint16
	product      uint16
	version      uint32
	name         [32]uint16
	// MIDIINCAPSW ends at byte 76. MIDIOUTCAPSW uses the full 84 bytes.
	extra [12]byte
}

func midiPort(direction string, preferred int, capsSize uintptr) (uintptr, error) {
	count, _, _ := winmm.NewProc(direction + "GetNumDevs").Call()
	getCaps := winmm.NewProc(direction + "GetDevCapsW")
	var names []string
	for index := uintptr(0); index < count; index++ {
		var caps midiCaps
		result, _, _ := getCaps.Call(index, uintptr(unsafe.Pointer(&caps)), capsSize)
		if result != 0 {
			continue
		}
		name := syscall.UTF16ToString(caps.name[:])
		names = append(names, fmt.Sprintf("%d=%q", index, name))
		if preferred == int(index) || (preferred == -1 && strings.Contains(strings.ToUpper(name), "X-TOUCH MINI")) {
			log.Printf("%s %d: %s", direction, index, name)
			return index, nil
		}
	}
	return 0, fmt.Errorf("%s: no matching port (available: %s)", direction, strings.Join(names, ", "))
}

//go:uintptrescapes
func midiCall(operation string, args ...uintptr) error {
	result, _, _ := winmm.NewProc(operation).Call(args...)
	if result != 0 {
		return fmt.Errorf("%s failed (WinMM error %d)", operation, result)
	}
	return nil
}

func openMIDIInput(preferred int) (*midiInput, error) {
	index, err := midiPort("midiIn", preferred, 76)
	if err != nil {
		return nil, err
	}
	in := &midiInput{messages: make(chan midiMessage, 256)}
	const (
		mimData          = 0x3C3
		callbackFunction = 0x30000
	)
	callback := syscall.NewCallback(func(_ uintptr, message uintptr, _ uintptr, packed uintptr, _ uintptr) uintptr {
		if message == mimData {
			select {
			case in.messages <- midiMessage{byte(packed), byte(packed >> 8), byte(packed >> 16)}:
			default:
			}
		}
		return 0
	})
	if err := midiCall("midiInOpen", uintptr(unsafe.Pointer(&in.handle)), index, callback, 0, callbackFunction); err != nil {
		return nil, err
	}
	if err := midiCall("midiInStart", in.handle); err != nil {
		in.close()
		return nil, err
	}
	return in, nil
}

func (in *midiInput) close() {
	_ = midiCall("midiInStop", in.handle)
	_ = midiCall("midiInClose", in.handle)
}

func openMIDIOutput(preferred int) (*midiOutput, error) {
	index, err := midiPort("midiOut", preferred, 84)
	if err != nil {
		return nil, err
	}
	out := &midiOutput{}
	if err := midiCall("midiOutOpen", uintptr(unsafe.Pointer(&out.handle)), index, 0, 0, 0); err != nil {
		return nil, err
	}
	return out, nil
}

func (out *midiOutput) close() {
	_ = midiCall("midiOutClose", out.handle)
}

func (out *midiOutput) setLED(status, note byte, on bool) error {
	packed := uintptr(status) | uintptr(note)<<8
	if on {
		packed |= 1 << 16
	}
	return midiCall("midiOutShortMsg", out.handle, packed)
}
