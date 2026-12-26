# Updating Jarvis

From 1.1.0 onwards, Jarvis is updated with a single file, **`Jarvis-Update-<version>.exe`**. It updates the installed copy in place. You don't reinstall, and your settings, history, finance records, backups and certificates stay where they are.

## Applying an update

1. Double-click **`Jarvis-Update-1.1.0.exe`**. If SmartScreen appears, choose **More info › Run anyway** (Jarvis isn't code-signed).
2. A small window shows each step. Jarvis asks you to confirm, then:
   1. **Finds your installation** (from Windows' installed-apps list, or the default folders) and reads its version.
   2. **Checks compatibility.** It refuses a downgrade and anything older than the minimum version. If the version is already installed, it says so and stops.
   3. **Closes Jarvis normally**, as **Exit** in the tray menu does, so the database is closed cleanly. If Jarvis doesn't close, it asks you to close it; it never force-closes.
   4. **Saves a copy** of the program files it will replace and of the database, in `%LOCALAPPDATA%\Jarvis\Updates\backup-<from>-to-<to>-<time>`.
   5. **Unpacks the new files** next to the old ones and checks every SHA-256 checksum.
   6. **Swaps the files** by renaming them. The new files are never written over a file in use.
   7. **Starts the new Jarvis once in check mode** (`Jarvis.exe --update-check`). That saves another copy of the database, applies the new database version (Finance tables) and runs an integrity check.
   8. If any step fails, it **puts the old version and the database copy back** and tells you. Nothing is lost.
   9. Updates the version shown in **Settings › Apps**, then **starts Jarvis**. Jarvis shows a one-time notice that it was updated.
3. **All-users installs** (in `C:\Program Files`): Windows asks for administrator permission, because only an administrator can change files there.

A log of every update is saved in `%LOCALAPPDATA%\Jarvis\Logs\update-<time>.log`.

### Options (Command Prompt)

```
Jarvis-Update-1.1.0.exe --manifest                 show what's inside the update
Jarvis-Update-1.1.0.exe --yes                      update without questions (silent)
Jarvis-Update-1.1.0.exe --target "D:\Apps\Jarvis"  update a copy in another folder
Jarvis-Update-1.1.0.exe --repair                   reinstall the program files of the same version
Jarvis-Update-1.1.0.exe --no-launch                don't start Jarvis afterwards
```

## If something goes wrong

- **Power cut or crash during an update:** run the updater again. It reads its journal (`%LOCALAPPDATA%\Jarvis\Updates\update-journal.json`), restores the previous version and database if the update was half-done, and then updates normally.
- **Going back manually:** close Jarvis and copy `Jarvis.exe` from the newest `Updates\backup-…\program` folder into the install folder. The database copy is in `…\data`. Jarvis 1.0.0 can still open a 1.1.0 database; it simply ignores the Finance tables.
- **Database copy made just before the upgrade:** `%LOCALAPPDATA%\Jarvis\DatabaseBackups\pre-upgrade-v1-to-v2-<time>.db`.

## Full installer

`Jarvis_Setup.exe` remains the **first-install and recovery** option. Running a newer installer over an existing installation also keeps your data, because it never touches `%LOCALAPPDATA%\Jarvis`. Use the updater for normal upgrades.

## Why the update contains the whole Jarvis.exe

Jarvis is a single self-contained program, so the "incremental" part of an update is that **only the program files are replaced**. The installer, your data, settings and backups are left alone. A byte-level patch (delta) of `Jarvis.exe` would be smaller, but it only works if the installed file matches the build machine's file exactly, and it fails in confusing ways when it doesn't. The update package is compressed (about 7 MB) and checksum-verified instead.

## For developers: building an update

`build.ps1` (Windows) and `build.sh` (Linux/macOS) build everything:

```
.\build.ps1 -Version 1.1.0
```

This produces `build\out\Jarvis.exe`, `build\out\Jarvis-Update-1.1.0.exe` and, with Inno Setup installed, `build\out\Jarvis_Setup.exe`. To build only the updater:

```
go run ./cmd/build-update -exe build/out/Jarvis.exe -version 1.1.0 -min-from 1.0.0
GOOS=windows GOARCH=amd64 go build -mod=vendor -trimpath -ldflags "-s -w" -o build/out/Jarvis-Update-1.1.0.exe ./cmd/jarvis-update
```

For each release: bump the version in `build/resources/jarvis.rc` and rebuild the `.syso` (see BUILD.md). Add any database change as a **new** migration at the end of `internal/store/migrations.go`; never edit a released one. The updater's validation compares the database version with the one in the update manifest.
