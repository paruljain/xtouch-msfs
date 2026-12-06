# Simulator verification

Run these checks in a loaded flight with avionics powered. For a report, record the simulator build, the aircraft title printed by the bridge, whether the aircraft is stock or an add-on, and its version if known.

| Check | Passing result |
| --- | --- |
| Aircraft identity | The intended profile loads. Switching aircraft extinguishes its old LEDs and clears pending knob turns. |
| AP | Engage and disengage from the X-Touch. Confirm the mode and LED. Repeat in the cockpit. |
| Heading | Turn both ways, verify the bug and heading mode. On the Cessna, sync to current heading with a knob press. |
| Altitude | Change the selected target both ways and confirm the displayed step. Try 100 and 1,000 ft on the Cessna. Verify capture happens only when the aircraft mode permits it. |
| Vertical speed | Engage VS and adjust the target both ways. Verify the LED clears when the aircraft switches out of VS. |
| Speed | Adjust target in the appropriate speed mode. Confirm the target changes and note when the aircraft refuses selected speed. |
| Other modes | Check ALT, FLC or FLCH, NAV or LNAV, and APR where the profile exposes them. Write down armed and active behavior separately. |
| External changes | Operate each mode in the cockpit and check the LED follows. Note any SimVar that disagrees with the primary flight display. |

If an airliner ignores a command, capture the event and numeric value using `-trace`, and record the cockpit control that did work. A passing software test only verifies the bridge's behavior. It takes a simulator session to verify the aircraft's response.
