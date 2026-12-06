# X-Touch MSFS

Use a Behringer X-Touch Mini as an autopilot panel for Microsoft Flight Simulator on Windows x64. The Go bridge receives MIDI through WinMM and sends aircraft commands through SimConnect. Button LEDs follow simulator readback, including changes made with the mouse.

## Get started

1. Download the Windows x64 ZIP from [GitHub Releases](https://github.com/paruljain/xtouch-msfs/releases). Extract it and keep the `profiles` folder beside `xtouch-ap.exe`.
2. Obtain the x64 SimConnect client DLL from the [MSFS SDK](https://docs.flightsimulator.com/msfs2024/html/1_Introduction/SDK_Installation.htm). The bridge checks beside the EXE and in the standard MSFS 2024 and 2020 SDK directories. For a custom installation, pass `-dll "C:\path\to\SimConnect.dll"`.
3. Connect the X-Touch Mini. Turn off MC mode, select Layer A, and load the aircraft in the simulator. The bridge defaults to MIDI input channel 11 and LED channel 12. Set encoder turns to **Relative 2** in X-TOUCH Editor or use `-encoder-mode absolute` with the factory absolute preset.
4. Open PowerShell in the extracted folder and run `.\xtouch-ap.exe`. The console names the connected simulator, aircraft title, and selected profile. Ctrl+C stops the bridge.

## Aircraft status

| Profile ID | Aircraft | Release status |
| --- | --- | --- |
| `c172-g1000` | Stock Cessna 172 Skyhawk G1000 | Auto-selected. The earlier AP/HDG and target altitude bindings flew in MSFS 2020 and 2024. The new profile and additional modes pass software tests and await simulator verification. |
| `b737-max8` | Stock Asobo Boeing 737 MAX 8 | Experimental MSFS 2024 mapping. |
| `b747-8i` | Stock Asobo Boeing 747-8i | Experimental mapping. |
| `a320neo-v2` | Stock iniBuilds Airbus A320neo V2 | Experimental mapping. Managed/selected FCU actions await aircraft-specific integration. |

An experimental profile requires an explicit choice. For example, start the bridge with `.\xtouch-ap.exe -profile b737-max8 -trace` in the stock MAX 8. The profile must still match the detected aircraft title. Untested controls may be ignored by the aircraft. If a title does not match, the console prints the exact title and commands stay idle. Edit the matching profile only after confirming the aircraft and developer. Add-on variants such as PMDG and FlyByWire require their own profiles.

## Layer A layout

| Control | Cessna 172 G1000 |
| --- | --- |
| Encoder 1 / press | Heading bug / sync to magnetic heading |
| Encoder 2 / press | Selected altitude / 100 or 1,000 ft per turn |
| Encoder 3 | Selected vertical speed |
| Encoder 4 | Selected airspeed |
| Upper row, left to right | AP, HDG, ALT, VS, FLC, NAV, APR |

To climb in the Cessna, select the target altitude with encoder 2, press VS, and adjust the vertical-speed target with encoder 3. Verify the PFD mode and annunciations. The LEDs represent the profile's SimVar readbacks, which may differ from an aircraft's armed/active indications until its mapping is verified.

## Diagnostics

| Command | Purpose |
| --- | --- |
| `.\xtouch-ap.exe -mode midi` | Show incoming MIDI. A default AP button press is channel 11, note 8. |
| `.\xtouch-ap.exe -mode led -led-note 3` | Light the fourth upper-row button for two seconds on the configured LED channel. |
| `.\xtouch-ap.exe -mode led-scan` | Try all 16 channels on the first upper-row LED and show the active channel. |
| `.\xtouch-ap.exe -mode sim` | Read simulator state without opening MIDI or sending commands. |
| `.\xtouch-ap.exe -trace` | Run the bridge and print both incoming MIDI and outgoing SimConnect commands. |

Use `-channel`, `-led-channel`, `-in` or `-out` to override MIDI settings. Stop the bridge before running a separate MIDI diagnostic. If Windows opens the port but MIDI stays blank, stop the bridge, reconnect the USB cable, and restart the bridge.

## Build and contribute

On Windows x64 with Go installed:

```powershell
go test ./...
go vet ./...
go build -trimpath -o xtouch-ap.exe .
```

Aircraft bindings are plain JSON in [profiles](profiles). Each file contains a unique ID, allowed title prefixes, independent turn and press bindings, and optional LED readback SimVars. Encoders declare increment/decrement key events and optional numeric event inputs. A G1000-style altitude encoder can provide an altitude readback in feet to pace changes. A mode button can specify a separate disconnect event with `off_command`. Its `state` is the Boolean SimVar that chooses the event and drives its LED.

For a new aircraft, copy a profile, give it a distinct ID, and set `experimental` to true. Verify the exact aircraft title, commands, target increments, cockpit-to-LED feedback, and profile changes in a loaded flight. In a contribution, include the exact simulator build, aircraft developer and variant, and results per control. See [the test checklist](docs/flight-checks.md).

Source code is available under the [MIT License](LICENSE).
