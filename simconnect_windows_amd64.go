package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	userAircraft      = 0
	dataTypeFloat64   = 4
	dataTypeString256 = 9
	periodNever       = 0
	periodSimFrame    = 3
	periodSecond      = 4
	requestChanged    = 1
	highestPriority   = 1
	groupIsPriority   = 0x10
	unusedDatumID     = 0xffffffff
	titleID           = 1
	aircraftLoadedID  = 1

	recvNull          = 0
	recvException     = 1
	recvOpen          = 2
	recvQuit          = 3
	recvEventFilename = 6
	recvSimObjectData = 8
	recvHeaderSize    = 12
	recvDataOffset    = 40
)

var errSimClosed = errors.New("MSFS closed SimConnect")

type simConnect struct {
	dll                      *syscall.DLL
	handle                   uintptr
	next, transmit, shutdown *syscall.Proc
	events                   map[string]uintptr
	activeID, lastID         uintptr
	fields                   []simField
}

func findSimConnectDLL(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	for _, path := range []string{
		filepath.Join(filepath.Dir(exe), "SimConnect.dll"),
		`C:\MSFS 2024 SDK\SimConnect SDK\lib\SimConnect.dll`,
		`C:\MSFS SDK\SimConnect SDK\lib\SimConnect.dll`,
	} {
		if file, err := os.Stat(path); err == nil && !file.IsDir() {
			return path, nil
		}
	}
	return "", errors.New("SimConnect.dll not found; install the simulator SDK and pass -dll with its path, or place it beside the bridge")
}

func openSimConnect(override string) (*simConnect, error) {
	path, err := findSimConnectDLL(override)
	if err != nil {
		return nil, err
	}
	dll, err := syscall.LoadDLL(path)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	s := &simConnect{dll: dll, events: map[string]uintptr{}, lastID: 100}
	if err := s.connect(); err != nil {
		s.close()
		return nil, err
	}
	log.Printf("SimConnect client: %s", path)
	return s, nil
}

func (s *simConnect) connect() error {
	for _, item := range []struct {
		name string
		proc **syscall.Proc
	}{
		{"SimConnect_Close", &s.shutdown},
		{"SimConnect_GetNextDispatch", &s.next},
		{"SimConnect_TransmitClientEvent", &s.transmit},
	} {
		proc, err := s.dll.FindProc(item.name)
		if err != nil {
			return err
		}
		*item.proc = proc
	}
	client := cString("X-Touch MSFS")
	if err := s.call("SimConnect_Open", uintptr(unsafe.Pointer(&s.handle)), uintptr(unsafe.Pointer(client)), 0, 0, 0, 0); err != nil {
		return fmt.Errorf("%w; start Microsoft Flight Simulator and load a flight", err)
	}
	if err := s.addField(titleID, "TITLE", "", dataTypeString256); err != nil {
		return err
	}
	loaded := cString("AircraftLoaded")
	if err := s.call("SimConnect_SubscribeToSystemEvent", s.handle, aircraftLoadedID, uintptr(unsafe.Pointer(loaded))); err != nil {
		return err
	}
	// An unfiltered title sample lets us rearm the same aircraft after a reload.
	return s.request(titleID, periodSecond, 0)
}

func (s *simConnect) addField(id uintptr, name, units string, kind uintptr) error {
	variable := cString(name)
	var unit *byte
	if units != "" {
		unit = cString(units)
	}
	if err := s.call("SimConnect_AddToDataDefinition", s.handle, id,
		uintptr(unsafe.Pointer(variable)), uintptr(unsafe.Pointer(unit)), kind, 0, unusedDatumID); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (s *simConnect) request(id, period, flags uintptr) error {
	return s.call("SimConnect_RequestDataOnSimObject", s.handle, id, id, userAircraft, period, flags, 0, 0, 0)
}

func (s *simConnect) selectProfile(p *profile) error {
	if s.activeID != 0 {
		if err := s.request(s.activeID, periodNever, 0); err != nil {
			return err
		}
		if err := s.call("SimConnect_ClearDataDefinition", s.handle, s.activeID); err != nil {
			return err
		}
		s.activeID, s.fields = 0, nil
	}
	if p == nil {
		return nil
	}
	s.lastID++
	fields := p.fields()
	for _, field := range fields {
		if err := s.addField(s.lastID, field.name, field.unit, dataTypeFloat64); err != nil {
			return err
		}
	}
	if err := s.request(s.lastID, periodSimFrame, requestChanged); err != nil {
		return err
	}
	s.activeID, s.fields = s.lastID, fields
	return nil
}

func cString(value string) *byte {
	encoded, _ := syscall.BytePtrFromString(value)
	return encoded
}

//go:uintptrescapes
func (s *simConnect) call(name string, args ...uintptr) error {
	proc, err := s.dll.FindProc(name)
	if err != nil {
		return err
	}
	result, _, _ := proc.Call(args...)
	return hresult(name, result)
}

func hresult(name string, result uintptr) error {
	if int32(result) < 0 {
		return fmt.Errorf("%s failed (HRESULT 0x%08X)", name, uint32(result))
	}
	return nil
}

func (s *simConnect) close() {
	if s.handle != 0 {
		s.shutdown.Call(s.handle)
	}
	_ = s.dll.Release()
}

func (s *simConnect) send(cmd command) error {
	id, mapped := s.events[cmd.Event]
	if !mapped {
		id = uintptr(len(s.events)) + 10
		name := cString(cmd.Event)
		if err := s.call("SimConnect_MapClientEventToSimEvent", s.handle, id, uintptr(unsafe.Pointer(name))); err != nil {
			return fmt.Errorf("%s: %w", cmd.Event, err)
		}
		s.events[cmd.Event] = id
	}
	result, _, _ := s.transmit.Call(s.handle, userAircraft, id, uintptr(cmd.Value), highestPriority, groupIsPriority)
	return hresult(cmd.Event, result)
}

func (s *simConnect) dispatch(onTitle func(string) error, onLoad func() error, update func(map[string]float64) error) error {
	for count := 0; count < 64; count++ {
		var data unsafe.Pointer
		var size uint32
		result, _, _ := s.next.Call(s.handle, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size)))
		if uint32(result) == 0x80004005 { // The client uses E_FAIL when its queue is empty.
			return nil
		}
		if err := hresult("SimConnect_GetNextDispatch", result); err != nil {
			return err
		}
		if data == nil || size < recvHeaderSize {
			return nil
		}
		packet := unsafe.Slice((*byte)(data), int(size))
		switch binary.LittleEndian.Uint32(packet[8:12]) {
		case recvNull:
			return nil
		case recvQuit:
			return errSimClosed
		case recvOpen:
			if size >= 284 {
				name, _, _ := strings.Cut(string(packet[12:268]), "\x00")
				log.Printf("Connected to %s %d.%d.%d.%d", name,
					binary.LittleEndian.Uint32(packet[268:272]), binary.LittleEndian.Uint32(packet[272:276]),
					binary.LittleEndian.Uint32(packet[276:280]), binary.LittleEndian.Uint32(packet[280:284]))
			}
		case recvEventFilename:
			if size >= 20 && binary.LittleEndian.Uint32(packet[16:20]) == aircraftLoadedID {
				if err := onLoad(); err != nil {
					return err
				}
			}
		case recvException:
			if size < 24 {
				return errors.New("truncated SimConnect exception")
			}
			return fmt.Errorf("SimConnect exception %d (send ID %d, index %d)", binary.LittleEndian.Uint32(packet[12:16]),
				binary.LittleEndian.Uint32(packet[16:20]), binary.LittleEndian.Uint32(packet[20:24]))
		case recvSimObjectData:
			if size < recvDataOffset {
				continue
			}
			id := uintptr(binary.LittleEndian.Uint32(packet[12:16]))
			payload := packet[recvDataOffset:]
			switch {
			case id == titleID:
				title, _, _ := strings.Cut(string(payload), "\x00")
				if err := onTitle(strings.TrimSpace(title)); err != nil {
					return err
				}
			case id == s.activeID && id != 0:
				if len(payload) < len(s.fields)*8 {
					return errors.New("truncated autopilot state")
				}
				state := make(map[string]float64, len(s.fields))
				for i, field := range s.fields {
					state[field.name] = math.Float64frombits(binary.LittleEndian.Uint64(payload[i*8 : i*8+8]))
				}
				if err := update(state); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
