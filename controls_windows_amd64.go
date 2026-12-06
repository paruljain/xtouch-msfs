package main

import (
	"errors"
	"log"
	"math"
	"time"
)

const (
	readbackTimeout = 300 * time.Millisecond
	maxTurnAge      = 180 * time.Millisecond
	maxQueuedTurns  = 8
	maxRelativeTurn = 10
)

type encoder struct {
	position int
	seen     bool
}

func (e *encoder) turns(value byte, relative bool) int {
	if relative {
		delta := int(value) - 64
		if delta < -maxRelativeTurn || delta > maxRelativeTurn {
			return 0
		}
		return delta
	}
	previous, seen := e.position, e.seen
	e.position, e.seen = int(value), true
	if !seen {
		return 0
	}
	return e.position - previous
}

type queuedTurn struct {
	command
	at time.Time
}

type knobState struct {
	encoder
	queue     []queuedTurn
	before    float64
	waitUntil time.Time
}

type cockpitControls struct {
	profile  *profile
	noteOn   byte
	relative bool
	coarse   bool
	state    map[string]float64
	knobs    [128]knobState
	setLED   func(byte, bool) error
}

func (c *cockpitControls) clearLEDs() error {
	if c.profile == nil {
		return nil
	}
	var err error
	for _, b := range c.profile.Buttons {
		if b.LED != nil {
			err = errors.Join(err, c.setLED(*b.LED, false))
		}
	}
	return err
}

func (c *cockpitControls) changeProfile(p *profile) error {
	err := c.clearLEDs()
	c.profile, c.state, c.coarse = p, nil, false
	c.knobs = [128]knobState{}
	return err
}

func (c *cockpitControls) update(state map[string]float64) error {
	if c.profile == nil {
		return nil
	}
	for _, b := range c.profile.Buttons {
		if b.State == "" {
			continue
		}
		on := state[b.State] != 0
		if c.state == nil || (c.state[b.State] != 0) != on {
			if b.LED != nil {
				if err := c.setLED(*b.LED, on); err != nil {
					return err
				}
			}
			log.Printf("%s = %t", b.State, on)
		}
	}
	c.state = state
	return nil
}

func (c *cockpitControls) handleMIDI(msg midiMessage, send func(command) error) error {
	if c.profile == nil || c.state == nil || msg.data1 > 127 {
		return nil
	}
	switch msg.status {
	case c.noteOn + 0x20:
		for _, k := range c.profile.Knobs {
			if k.CC == msg.data1 {
				return c.turn(k, msg.data2, time.Now(), send)
			}
		}
	case c.noteOn, c.noteOn - 0x10:
		for _, b := range c.profile.Buttons {
			if b.Note == msg.data1 {
				return c.press(b, msg.status == c.noteOn && msg.data2 != 0, send)
			}
		}
	}
	return nil
}

func (c *cockpitControls) turn(k knob, value byte, now time.Time, send func(command) error) error {
	state := &c.knobs[k.CC]
	turns := state.turns(value, c.relative)
	cmd := k.Up
	if turns < 0 {
		turns, cmd = -turns, k.Down
	}
	if c.coarse && k.Coarse != 0 {
		cmd.Value = k.Coarse
	}
	for i := 0; i < turns; i++ {
		if k.Readback == "" {
			if err := send(cmd); err != nil {
				return err
			}
			continue
		}
		if len(state.queue) > 0 && state.queue[0].Event != cmd.Event {
			state.queue = state.queue[:0]
		}
		if len(state.queue) == maxQueuedTurns {
			state.queue = state.queue[1:]
		}
		state.queue = append(state.queue, queuedTurn{cmd, now})
	}
	return nil
}

func (c *cockpitControls) flush(now time.Time, send func(command) error) error {
	if c.profile == nil || c.state == nil {
		return nil
	}
	for _, k := range c.profile.Knobs {
		state := &c.knobs[k.CC]
		for len(state.queue) > 0 && now.Sub(state.queue[0].at) > maxTurnAge {
			state.queue = state.queue[1:]
		}
		current := c.state[k.Readback]
		if len(state.queue) == 0 || (current == state.before && now.Before(state.waitUntil)) {
			continue
		}
		if err := send(state.queue[0].command); err != nil {
			return err
		}
		state.queue = state.queue[1:]
		state.before, state.waitUntil = current, now.Add(readbackTimeout)
	}
	return nil
}

func (c *cockpitControls) press(b button, pressed bool, send func(command) error) error {
	if !pressed {
		// Reassert simulator feedback if the X-Touch changes the LED on release.
		if b.LED != nil {
			return c.setLED(*b.LED, c.state[b.State] != 0)
		}
		return nil
	}
	cmd := b.Command
	switch b.Action {
	case "magnetic-heading":
		heading := c.state["PLANE HEADING DEGREES MAGNETIC"]
		if math.IsNaN(heading) || math.IsInf(heading, 0) {
			return nil
		}
		degrees := int(math.Round(math.Mod(heading, 360)))
		cmd.Value = uint32((degrees + 360) % 360)
	case "altitude-step":
		c.coarse = !c.coarse
		for _, k := range c.profile.Knobs {
			if k.Coarse != 0 {
				if c.coarse {
					log.Printf("Altitude step: %d ft.", k.Coarse)
				} else {
					log.Printf("Altitude step: %d ft.", k.Up.Value)
				}
				break
			}
		}
		return nil
	}
	if b.OffCommand != nil && c.state[b.State] != 0 {
		cmd = *b.OffCommand
	}
	return send(cmd)
}
