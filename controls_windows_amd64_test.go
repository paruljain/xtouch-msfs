package main

import (
	"reflect"
	"testing"
	"time"
)

func TestCessnaControls(t *testing.T) {
	profiles, err := loadProfiles("profiles")
	if err != nil {
		t.Fatal(err)
	}
	p := selectProfile(profiles, "Cessna Skyhawk G1000 Asobo", "")
	if p == nil {
		t.Fatal("Cessna profile missing")
	}
	type light struct {
		note byte
		on   bool
	}
	var sent []command
	var lights []light
	send := func(cmd command) error {
		sent = append(sent, cmd)
		return nil
	}
	c := cockpitControls{noteOn: 0x9A, profile: p, relative: true, setLED: func(note byte, on bool) error {
		lights = append(lights, light{note, on})
		return nil
	}}
	state := map[string]float64{"AUTOPILOT MASTER": 1, "PLANE HEADING DEGREES MAGNETIC": 359.8, "AUTOPILOT ALTITUDE LOCK VAR:1": 4000}
	if err := c.update(state); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []midiMessage{
		{0xBA, 1, 65}, {0xBA, 1, 65}, {0xBA, 1, 63},
		{0x9A, 0, 127}, {0x9A, 0, 0}, {0x9A, 8, 127}, {0x8A, 8, 0},
		{0x9A, 9, 127}, {0xBA, 3, 65}, {0xBA, 4, 63},
		{0x9A, 11, 127}, {0x9A, 10, 127}, {0x9A, 12, 127},
		{0xBA, 2, 65},
	} {
		if err := c.handleMIDI(msg, send); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	if err := c.flush(now, send); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []midiMessage{{0x9A, 1, 127}, {0xBA, 2, 63}} {
		if err := c.handleMIDI(msg, send); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.flush(now.Add(time.Millisecond), send); err != nil {
		t.Fatal(err)
	}
	want := []command{
		{"HEADING_BUG_INC", 0}, {"HEADING_BUG_INC", 0}, {"HEADING_BUG_DEC", 0}, {"HEADING_BUG_SET", 0},
		{"AP_MASTER", 0}, {"AP_HDG_HOLD", 0}, {"AP_VS_VAR_INC", 0}, {"AP_SPD_VAR_DEC", 0},
		{"AP_VS_HOLD", 0}, {"AP_ALT_HOLD", 0}, {"FLIGHT_LEVEL_CHANGE", 0}, {"AP_ALT_VAR_INC", 100},
	}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("sent %v, want %v", sent, want)
	}
	if err := c.update(map[string]float64{"AUTOPILOT MASTER": 1, "AUTOPILOT ALTITUDE LOCK VAR:1": 4100, "AUTOPILOT VERTICAL HOLD": 1}); err != nil {
		t.Fatal(err)
	}
	if err := c.flush(now.Add(20*time.Millisecond), send); err != nil {
		t.Fatal(err)
	}
	if last := sent[len(sent)-1]; last != (command{"AP_ALT_VAR_DEC", 1000}) {
		t.Fatalf("coarse reversal sent %v", last)
	}
	if last := lights[len(lights)-1]; last != (light{3, true}) {
		t.Fatalf("cockpit VS activation set %v", last)
	}
}

func TestProfileSelection(t *testing.T) {
	profiles, err := loadProfiles("profiles")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ title, override, want string }{
		{"Cessna Skyhawk G1000 Asobo Kenmore", "", "c172-g1000"},
		{"Cessna 172SP Classic", "", ""},
		{"Boeing 737 MAX 8", "", ""},
		{"Boeing 737 MAX 8", "b737-max8", "b737-max8"},
		{"PMDG 737-800", "b737-max8", ""},
		{"Boeing 747-8i Asobo", "b747-8i", "b747-8i"},
		{"Airbus A320neo V2", "a320neo-v2", "a320neo-v2"},
		{"FlyByWire A320neo", "a320neo-v2", ""},
	} {
		got := ""
		if p := selectProfile(profiles, tt.title, tt.override); p != nil {
			got = p.ID
		}
		if got != tt.want {
			t.Errorf("%q override %q: got %q, want %q", tt.title, tt.override, got, tt.want)
		}
	}
}

func TestSwitchDropsPendingAndWaitsForNewState(t *testing.T) {
	p := &profile{Knobs: []knob{{CC: 2, Up: command{"UP", 100}, Down: command{"DOWN", 100}, Readback: "ALT"}}}
	c := cockpitControls{profile: p, noteOn: 0x9A, relative: true, state: map[string]float64{"ALT": 500}, setLED: func(byte, bool) error { return nil }}
	check := func(cmd command) error { t.Fatalf("unexpected command %v", cmd); return nil }
	now := time.Now()
	if err := c.turn(p.Knobs[0], 65, now.Add(-time.Second), check); err != nil {
		t.Fatal(err)
	}
	if err := c.flush(now, check); err != nil {
		t.Fatal(err)
	}
	if err := c.turn(p.Knobs[0], 65, now, check); err != nil {
		t.Fatal(err)
	}
	if err := c.changeProfile(p); err != nil {
		t.Fatal(err)
	}
	if err := c.handleMIDI(midiMessage{0xBA, 2, 65}, check); err != nil {
		t.Fatal(err)
	}
	if err := c.flush(now, check); err != nil {
		t.Fatal(err)
	}
	if len(c.knobs[2].queue) != 0 {
		t.Fatal("stale turns survived the profile reset")
	}
}
