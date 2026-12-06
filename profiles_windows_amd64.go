package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type command struct {
	Event string `json:"event"`
	Value uint32 `json:"value,omitempty"`
}

type knob struct {
	Name     string  `json:"name"`
	CC       byte    `json:"cc"`
	Up       command `json:"up"`
	Down     command `json:"down"`
	Coarse   uint32  `json:"coarse,omitempty"`
	Readback string  `json:"readback,omitempty"`
}

type button struct {
	Name       string   `json:"name"`
	Note       byte     `json:"note"`
	Command    command  `json:"command"`
	OffCommand *command `json:"off_command,omitempty"`
	Action     string   `json:"action,omitempty"`
	LED        *byte    `json:"led,omitempty"`
	State      string   `json:"state,omitempty"`
}

type profile struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	TitlePrefixes []string `json:"title_prefixes"`
	Experimental  bool     `json:"experimental,omitempty"`
	Knobs         []knob   `json:"knobs"`
	Buttons       []button `json:"buttons"`
}

func loadProfiles(dir string) ([]profile, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no aircraft profiles in %s; use -profiles to locate them", dir)
	}
	var profiles []profile
	ids := map[string]bool{}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var p profile
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		err = d.Decode(&p)
		if err == nil && d.Decode(new(any)) != io.EOF {
			err = fmt.Errorf("expected one JSON profile")
		}
		if err == nil {
			err = p.validate()
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if ids[p.ID] {
			return nil, fmt.Errorf("duplicate profile ID %q", p.ID)
		}
		ids[p.ID] = true
		profiles = append(profiles, p)
	}
	return profiles, nil
}

func (p profile) validate() error {
	if p.ID == "" || p.Name == "" || len(p.TitlePrefixes) == 0 {
		return fmt.Errorf("id, name and title_prefixes are required")
	}
	for _, prefix := range p.TitlePrefixes {
		if strings.TrimSpace(prefix) == "" {
			return fmt.Errorf("empty title prefix")
		}
	}
	validEvent := func(event string) bool {
		return event != "" && !strings.ContainsAny(event, " .\x00")
	}
	cc, notes, leds := map[byte]bool{}, map[byte]bool{}, map[byte]bool{}
	for _, k := range p.Knobs {
		if k.CC > 127 || cc[k.CC] || !validEvent(k.Up.Event) || !validEvent(k.Down.Event) {
			return fmt.Errorf("invalid or duplicate encoder CC %d", k.CC)
		}
		cc[k.CC] = true
	}
	for _, b := range p.Buttons {
		if b.Note > 127 || notes[b.Note] {
			return fmt.Errorf("invalid or duplicate button note %d", b.Note)
		}
		notes[b.Note] = true
		switch b.Action {
		case "", "magnetic-heading":
			if !validEvent(b.Command.Event) {
				return fmt.Errorf("invalid event on button note %d", b.Note)
			}
		case "altitude-step":
		default:
			return fmt.Errorf("unknown action %q on button note %d", b.Action, b.Note)
		}
		if b.OffCommand != nil && (b.State == "" || b.Action != "" || !validEvent(b.OffCommand.Event)) {
			return fmt.Errorf("invalid off_command on button note %d", b.Note)
		}
		if b.LED != nil {
			if *b.LED > 15 || leds[*b.LED] || b.State == "" {
				return fmt.Errorf("invalid or duplicate LED on button note %d", b.Note)
			}
			leds[*b.LED] = true
		}
	}
	return nil
}

func matchesAircraft(p profile, title string) bool {
	title = strings.ToLower(strings.TrimSpace(title))
	for _, prefix := range p.TitlePrefixes {
		if strings.HasPrefix(title, strings.ToLower(prefix)) {
			return true
		}
	}
	return false
}

func selectProfile(profiles []profile, title, override string) *profile {
	var match *profile
	for i := range profiles {
		p := &profiles[i]
		if (override == "" && p.Experimental) || (override != "" && p.ID != override) || !matchesAircraft(*p, title) {
			continue
		}
		if match != nil {
			return nil
		}
		match = p
	}
	return match
}

type simField struct{ name, unit string }

func (p *profile) fields() []simField {
	fields := []simField{
		{"PLANE HEADING DEGREES MAGNETIC", "Degrees"},
	}
	seen := map[string]bool{fields[0].name: true}
	for _, k := range p.Knobs {
		if k.Readback != "" && !seen[k.Readback] {
			fields = append(fields, simField{k.Readback, "Feet"})
			seen[k.Readback] = true
		}
	}
	for _, b := range p.Buttons {
		if b.State != "" && !seen[b.State] {
			fields = append(fields, simField{b.State, "Bool"})
			seen[b.State] = true
		}
	}
	return fields
}
