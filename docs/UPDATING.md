# Updating Jarvis

**On a Mac:** quit Jarvis (**Settings › Quit Jarvis**), replace the app in Applications with the new one and open it. The rest of this page is about Windows.

One file, **`Jarvis-<version>-Windows-Setup.exe`**, installs Jarvis or updates it in place. Your settings, history, finance records, backups and certificates stay where they are.

## Applying an update

1. Double-click **`Jarvis-5.0.0-Windows-Setup.exe`**. If SmartScreen appears, choose **More info › Run anyway** (Jarvis isn't code-signed).
2. The window shows the version you have and the version you get. Click **Update**. Jarvis then:
   1. **Finds your installation** (from Windows' installed-apps list, or the default folders) and reads its version.
   2. **Checks compatibility.** It refuses a downgrade and anything older than the minimum version. If the version is already installed, it offers a repair.
   3. **Closes Jarvis normally**, as **Exit** in the tray menu does. If Jarvis doesn't close, it asks you to close it; it never force-closes.
   4. **Saves a copy** of the program files it will replace and of the database, in `%LOCALAPPDATA%\Jarvis\Updates\backup-<from>-to-<to>-<time>`.
   5. **Unpacks the new files** next to the old ones and checks every SHA-256 checksum.
   6. **Swaps the files** by renaming them. The new files are never written over a file in use.
   7. **Starts the new Jarvis once in check mode** (`Jarvis.exe --update-check`). That saves another copy of the database, applies the new database version and runs an integrity check.
   8. If any step fails, it **puts the old version and the database copy back** and tells you.
   9. Updates the version shown in **Settings › Apps**. Click **Open Jarvis** to start it.
3. **All-users installs** (in `C:\Program Files`): Windows asks for administrator permission, because only an administrator can change files there.

A log of every update is saved in `%LOCALAPPDATA%\Jarvis\Logs\setup-<time>.log`.

### Options (Command Prompt)

```
Jarvis-5.0.0-Windows-Setup.exe --manifest                 show what's inside the update
Jarvis-5.0.0-Windows-Setup.exe --yes                      update without questions (silent)
Jarvis-5.0.0-Windows-Setup.exe --target "D:\Apps\Jarvis"  update a copy in another folder
Jarvis-5.0.0-Windows-Setup.exe --repair                   reinstall the program files of the same version
Jarvis-5.0.0-Windows-Setup.exe --no-launch                don't start Jarvis afterwards
```

## If something goes wrong

- **Power cut or crash during an update:** run the setup file again. It reads its journal (`%LOCALAPPDATA%\Jarvis\Updates\update-journal.json`), restores the previous version and database if the update was half-done, and then updates normally.
- **Going back manually:** close Jarvis and copy `Jarvis.exe` from the newest `Updates\backup-…\program` folder into the install folder. The database copy is in `…\data`. Use the database copy too, so program and data match.
- **Database copy made just before the upgrade:** `%LOCALAPPDATA%\Jarvis\DatabaseBackups\pre-upgrade-v<from>-to-v<to>-<time>.db`.

## Why the update contains the whole Jarvis.exe

Jarvis is a single self-contained program, so the "incremental" part of an update is that **only the program files are replaced**. The installer, your data, settings and backups are left alone. A byte-level patch (delta) of `Jarvis.exe` would be smaller, but it only works if the installed file matches the build machine's file exactly, and it fails in confusing ways when it doesn't. The update package is compressed (about 7 MB) and checksum-verified instead.

## For developers: building an update

`build.ps1` (Windows) and `build.sh` (Linux/macOS) build everything:

```
.\build.ps1 -Version 5.0.0
```

This produces `build\out\Jarvis-5.0.0-Windows-Setup.exe` and `build\out\Jarvis-5.0.0-Mac.zip`. The Windows file holds the update package and, with Inno Setup installed, the first-install part. See [BUILD.md](BUILD.md).

For each release: bump the version in `build/resources/jarvis.rc` and rebuild the `.syso` (see BUILD.md). Add any database change as a **new** migration at the end of `internal/store/migrations.go`; never edit a released one. The updater's validation compares the database version with the one in the update manifest.
