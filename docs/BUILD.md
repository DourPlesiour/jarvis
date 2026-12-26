# Building Jarvis

Jarvis builds into a single `Jarvis.exe` (Windows x64) plus an Inno Setup installer, `Jarvis_Setup.exe`. The exe needs no runtime on the target PC. All Go dependencies are vendored in `vendor/`, so a build works offline.

## What you need

| Tool | Version | Where |
|---|---|---|
| Go | 1.24 or newer | https://go.dev/dl/ |
| Inno Setup | 6.x (for the installer only) | https://jrsoftware.org/isdl.php |
| Microsoft Edge WebView2 Runtime | Any (on the PC that *runs* Jarvis; built into Windows 11) | https://developer.microsoft.com/microsoft-edge/webview2/ |

No C compiler is needed: SQLite runs as WebAssembly inside the Go binary (`CGO_ENABLED=0`).

## On Windows (recommended)

1. Install Go and Inno Setup 6.
2. Open PowerShell in the source folder.
3. Run:

   ```powershell
   .\build.ps1                 # version 1.1.0
   .\build.ps1 -Version 1.1.1  # or a specific version
   ```

The script runs the tests, builds `build\out\Jarvis.exe` and the updater `build\out\Jarvis-Update-<version>.exe` (see [UPDATING.md](UPDATING.md)), and, if Inno Setup is found in its default location, builds `build\out\Jarvis_Setup.exe`.

If PowerShell blocks the script, run `Set-ExecutionPolicy -Scope Process Bypass` first, in the same window.

## On Linux or macOS (cross-compile)

```bash
./build.sh                                  # tests + Jarvis.exe + Jarvis-Update-<version>.exe
VERSION=1.1.1 ./build.sh                    # set the version
ISCC=~/.wine/drive_c/InnoSetup6/ISCC.exe ./build.sh   # also build the installer through Wine
```

Notes for Wine:
- Use the 64-bit Inno Setup compiler path that exists in your Wine prefix.
- `Compression=lzma2/max` is used rather than `ultra64`, because the 32-bit compiler runs out of memory under Wine with `ultra64`.
- Running the *installer* under Wine needs a display (`xvfb-run -a wine Jarvis_Setup.exe …`). Without one, Inno Setup fails with "System Error. Code: 120".

## Manual build commands

```bash
# tests (pure-Go tests run on any OS; Windows-only code is behind build tags)
go test ./...

# Windows exe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -trimpath \
  -ldflags "-s -w -H windowsgui -X jarvis/internal/config.Version=1.0.0" \
  -o build/out/Jarvis.exe ./cmd/jarvis

# installer (run from the source folder; on Windows use "ISCC.exe")
ISCC /Qp /DAppVersion=1.0.0 installer/jarvis.iss
```

`-H windowsgui` makes it a GUI app with no console window. `Jarvis.exe --selftest` and `--version` attach to the parent console when run from a terminal, so their output still appears.

## Windows resources (icon, manifest, version info)

`cmd/jarvis/rsrc_windows_amd64.syso` is linked into the exe automatically. It holds:

- the Jarvis icon (`build/resources/jarvis.ico`, 16–256 px)
- the application manifest (`build/resources/jarvis.manifest`: Per-Monitor V2 DPI awareness, `asInvoker`, long paths, Windows 10/11 compatibility, Common Controls 6)
- the VERSIONINFO block (`build/resources/jarvis.rc`)

The `.syso` is committed, so you only need to rebuild it if you change the icon, the manifest or the version info. With MinGW binutils:

```bash
cd build/resources
x86_64-w64-mingw32-windres --preprocessor=cpp --preprocessor-arg=-P \
  -O coff -i jarvis.rc -o ../../cmd/jarvis/rsrc_windows_amd64.syso
```

When releasing a new version, update `FILEVERSION`, `PRODUCTVERSION`, `FileVersion` and `ProductVersion` in `jarvis.rc`, rebuild the `.syso`, then build with the new `-Version`/`VERSION`.

## Updating dependencies

```bash
go get <module>@<version>
go mod vendor
go test ./...
```

`go.mod` has `replace` directives pointing at `../deps/…` that were used in the original offline build environment. With `-mod=vendor` (the default when `vendor/` exists) they aren't read. If you update dependencies with network access, remove those `replace` lines first.

Pinned versions (newer releases need Go 1.26):
- `github.com/ncruces/go-sqlite3` v0.32.0
- `golang.org/x/sys` v0.41.0

The web interface uses vendored Preact 10.29.8 and htm 3.1.1 ES modules (`internal/api/web/vendor/`), with no Node or build step.

## Developing without Windows

On Linux/macOS, `go run ./cmd/jarvis --serve` starts the local API and prints a URL you can open in Chrome. Windows-only functions return safe fallbacks. Environment variables help simulate a Windows profile:

| Variable | Effect |
|---|---|
| `JARVIS_FAKE_HOME` | Folder used as the user profile (Documents, Downloads…) |
| `JARVIS_FAKE_SYSROOT` | Folder used as `C:\Windows` / Program Files for Safety Guard tests |
| `JARVIS_FAKE_APPS` | JSON file of "installed apps" for Inventory |
| `JARVIS_FAKE_STARTUP` | JSON file of startup entries |
| `JARVIS_NO_SHELL=1` | Don't open files or folders |
| `JARVIS_DEV_LOOPBACK=1` | Let Wireless Transfer listen on 127.0.0.1 (for browser testing) |
| `JARVIS_PORT` | Fixed port for the local API |
| `JARVIS_DEBUG=1` | (Windows) enable WebView2 DevTools and the context menu |

`python3 tools/make_devenv.py` creates a ready-made fake profile in `/tmp/jenv`.

## Checking a build on a real PC

1. Install with `Jarvis_Setup.exe` (or run `Jarvis.exe` directly).
2. Open Command Prompt or PowerShell.
3. Run:

   ```
   "%LOCALAPPDATA%\Programs\Jarvis\Jarvis.exe" --selftest
   ```

   For an all-users install, use `"C:\Program Files\Jarvis\Jarvis.exe" --selftest`.

The self-test checks known folders, Safety Guard levels, SQLite, journaled move and undo, Recycle Bin, registry reads and startup entries. It uses a temporary folder and cleans up after itself. Each line shows PASS, FAIL or INFO.

## Finance and updater notes (1.1.0)

- **New dependency:** `github.com/go-pdf/fpdf` v0.9.0 (MIT, standard library only). Only its root package is vendored in `vendor/github.com/go-pdf/fpdf`.
- **Fonts:** `internal/finance/fonts/` holds subsets of Noto Sans (Latin) and Noto Sans Bengali (৳), embedded in the exe (SIL OFL 1.1).
- **Version resource:** `cmd/jarvis/rsrc_windows_amd64.syso` carries version 1.1.0. It was patched in place (same-length fields) because no resource compiler was available in the build environment; `jarvis.rc` matches it, so a normal `windres` rebuild gives the same result. `cmd/jarvis-update/` uses a copy of the same resource (icon + manifest).
- **Update package:** `go run ./cmd/build-update -exe build/out/Jarvis.exe -version X` writes `cmd/jarvis-update/payload/update.zip`, which `go build ./cmd/jarvis-update` embeds. The build scripts do both and delete the zip afterwards.
- **Tests:** `go test ./...` now includes the finance package, the finance API, database migration from 1.0.0 and the updater (rollback, recovery, compatibility). The updater tests run on Linux/macOS (they use stand-in executables).
