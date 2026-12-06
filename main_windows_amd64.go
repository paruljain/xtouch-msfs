package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"
)

func main() {
	log.SetFlags(log.Ltime)
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	mode := flag.String("mode", "bridge", "bridge, midi (monitor), led (light for two seconds), led-scan, or sim (read only)")
	dll := flag.String("dll", "", "override the SimConnect client DLL path")
	profilesDir := flag.String("profiles", "", "override the aircraft profile directory")
	profileID := flag.String("profile", "", "explicit aircraft profile ID; must match the loaded aircraft")
	channel := flag.Int("channel", 11, "MIDI input channel (1–16)")
	note := flag.Int("note", 8, "MIDI input note for the AP button (0–127)")
	ledChannel := flag.Int("led-channel", 12, "X-Touch global MIDI channel for LED output (1–16)")
	ledNote := flag.Int("led-note", 0, "MIDI output note for the AP LED (0–15)")
	encoderMode := flag.String("encoder-mode", "relative2", "Layer A encoder preset: absolute or relative2")
	trace := flag.Bool("trace", false, "log incoming MIDI and outgoing SimConnect commands")
	input := flag.Int("in", -1, "MIDI input index (-1 finds X-TOUCH MINI)")
	output := flag.Int("out", -1, "MIDI output index (-1 finds X-TOUCH MINI)")
	flag.Parse()

	if *channel < 1 || *channel > 16 || *note < 0 || *note > 127 ||
		*ledChannel < 1 || *ledChannel > 16 || *ledNote < 0 || *ledNote > 15 || *input < -1 || *output < -1 {
		return errors.New("invalid channel, note, or MIDI port index")
	}
	if *encoderMode != "absolute" && *encoderMode != "relative2" {
		return fmt.Errorf("unknown encoder mode %q; use absolute or relative2", *encoderMode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	status := byte(0x90 + *channel - 1)
	ledStatus := byte(0x90 + *ledChannel - 1)

	switch *mode {
	case "midi":
		midi, err := openMIDIInput(*input)
		if err != nil {
			return err
		}
		defer midi.close()
		log.Print("Press a button or turn a knob. Ctrl+C exits.")
		for {
			select {
			case <-ctx.Done():
				return nil
			case msg := <-midi.messages:
				logMIDI(msg)
			}
		}
	case "led", "led-scan":
		midi, err := openMIDIOutput(*output)
		if err != nil {
			return err
		}
		defer midi.close()
		if *mode == "led-scan" {
			return scanLEDChannels(ctx, midi, byte(*ledNote))
		}
		log.Print("The AP button LED should light for two seconds.")
		return pulseLED(ctx, midi, ledStatus, byte(*ledNote), 2*time.Second)
	case "sim", "bridge":
		dir := *profilesDir
		if dir == "" {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			dir = filepath.Join(filepath.Dir(exe), "profiles")
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				dir = "profiles"
			}
		}
		profiles, err := loadProfiles(dir)
		if err != nil {
			return err
		}
		profileFound := *profileID == ""
		for i := range profiles {
			p := &profiles[i]
			profileFound = profileFound || p.ID == *profileID
			// Keep the original AP MIDI overrides available.
			for j := range p.Buttons {
				b := &p.Buttons[j]
				if b.Note == 8 {
					b.Note, b.LED = byte(*note), ledNoteByte(*ledNote, b.LED)
					break
				}
			}
			if err := p.validate(); err != nil {
				return fmt.Errorf("%s: %w", p.ID, err)
			}
		}
		if !profileFound {
			return fmt.Errorf("aircraft profile %q was not found", *profileID)
		}
		var messages <-chan midiMessage
		controls := &cockpitControls{
			noteOn:   status,
			relative: *encoderMode == "relative2",
			setLED:   func(byte, bool) error { return nil },
		}
		if *mode == "bridge" {
			in, err := openMIDIInput(*input)
			if err != nil {
				return err
			}
			defer in.close()
			out, err := openMIDIOutput(*output)
			if err != nil {
				return err
			}
			defer out.close()
			messages = in.messages
			controls.setLED = func(note byte, on bool) error {
				return out.setLED(ledStatus, note, on)
			}
			defer func() { _ = controls.clearLEDs() }()
			log.Printf("Layer A encoder mode: %s.", *encoderMode)
		}
		sim, err := openSimConnect(*dll)
		if err != nil {
			return err
		}
		defer sim.close()
		return bridge(ctx, sim, messages, controls, profiles, *profileID, *trace)
	default:
		return fmt.Errorf("unknown mode %q (see -help)", *mode)
	}
}

func ledNoteByte(override int, existing *byte) *byte {
	if existing == nil || override == 0 {
		return existing
	}
	note := byte(override)
	return &note
}

func scanLEDChannels(ctx context.Context, midi *midiOutput, note byte) error {
	log.Print("Watch the upper-left button. Note the channel printed when it lights. Ctrl+C stops the scan.")
	for channel := 1; channel <= 16 && ctx.Err() == nil; channel++ {
		log.Printf("Testing LED channel %d, note %d", channel, note)
		if err := pulseLED(ctx, midi, byte(0x90+channel-1), note, 1200*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

func pulseLED(ctx context.Context, midi *midiOutput, status, note byte, duration time.Duration) error {
	if err := midi.setLED(status, note, true); err != nil {
		return err
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
	return midi.setLED(status, note, false)
}

func logMIDI(msg midiMessage) {
	log.Printf("MIDI %02X %02X %02X  channel=%d data1=%d data2=%d", msg.status, msg.data1, msg.data2, (msg.status&15)+1, msg.data1, msg.data2)
}

func bridge(ctx context.Context, sim *simConnect, messages <-chan midiMessage, controls *cockpitControls, profiles []profile, override string, trace bool) error {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	log.Print("Waiting for the aircraft title from MSFS. Ctrl+C exits.")
	send := sim.send
	if trace {
		send = func(cmd command) error {
			err := sim.send(cmd)
			if err == nil {
				log.Printf("SimConnect queued %s (%d)", cmd.Event, cmd.Value)
			}
			return err
		}
	}
	var currentTitle string
	clear := func() error {
		currentTitle = ""
		return errors.Join(controls.changeProfile(nil), sim.selectProfile(nil))
	}
	onTitle := func(title string) error {
		if title == currentTitle {
			return nil
		}
		if err := clear(); err != nil {
			return err
		}
		currentTitle = title
		p := selectProfile(profiles, title, override)
		if p == nil {
			log.Printf("Aircraft %q has no active profile. Controls are idle.", title)
			return nil
		}
		log.Printf("Aircraft %q matched %s (%s, experimental=%t).", title, p.Name, p.ID, p.Experimental)
		// Flush events captured before the new aircraft is ready.
		for pending := len(messages); pending > 0; pending-- {
			<-messages
		}
		if err := controls.changeProfile(p); err != nil {
			return err
		}
		return sim.selectProfile(p)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case msg := <-messages:
			if trace {
				logMIDI(msg)
			}
			if err := controls.handleMIDI(msg, send); err != nil {
				return err
			}
		case <-ticker.C:
			err := sim.dispatch(onTitle, clear, controls.update)
			if errors.Is(err, errSimClosed) {
				log.Print("MSFS disconnected.")
				return nil
			}
			if err != nil {
				return err
			}
			if err := controls.flush(time.Now(), send); err != nil {
				return err
			}
		}
	}
}
