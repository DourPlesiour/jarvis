# Development status — Jarvis 6.0.0

Last updated: 2 January 2027

The source of 1.2.0–1.4.0 was lost. 5.0.0 was rebuilt from the 1.1.0 source, and the missing features were recreated from the published 1.4.0 program.

## New in 6.0.0, tested on Windows 11

| Check | Result |
|---|---|
| `go test ./...` | All packages pass |
| Volume, balance, mute, turning a sound device off and on | Works, settings put back |
| Bluetooth switch and screen brightness, set to the value they already had | Accepted |
| Wallpaper Engine: change one monitor, then put the old one back | Works |
| Tray: list of running icons | Matches the tray |
| Schedules and countdown | Tested with a stand-in for the real shutdown |

Not tested: a real shutdown, restart or sleep from Jarvis, waking by schedule, switching the default sound device, turning USB devices off, removing USB drives, closing tray programs, setting a Windows picture, and hearing the equalizer.

## Tested for 5.0.0 on Windows 11

| Check | Result |
|---|---|
| `go test ./...` | All packages pass |
| `Jarvis.exe --selftest` | All checks pass |
| Same 61 finance requests sent to 1.4.0 and 5.0.0 | Same figures |
| Upgrade of a 1.4.0 database (copy) | Same record counts, integrity ok, copy made first |
| Every page in light and dark, 1024 and 1360 px wide | No script errors, no sideways scrolling |
| Setup window: first install, update from 1.4.0, repair, removal | Works; data kept |
| Mac app: both chips built, signature and package checked by the build tool | Correct |
| Mac app on real Macs at GitHub, Intel and Apple chip: tests, Apple's signature check, start | Passes |
| App window and full-screen break | Shown, ended by itself, skipped with Esc |

## Not tested yet

- The Mac app used by hand
- Pairing with a real Android phone in this version
- Breaks on more than one monitor, and the *Lock Windows* style
- All-users installation with the administrator prompt

Known limits are in [docs/KNOWN_LIMITATIONS.md](docs/KNOWN_LIMITATIONS.md).
