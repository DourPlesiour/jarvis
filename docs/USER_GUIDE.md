# Jarvis — User Guide

Jarvis is your personal control center for Windows and Mac. Everything runs on your computer: no account, no cloud, no telemetry. The only network features are Wireless Transfer, which only works on your own Wi-Fi, and exchange rates in Finance.

On a Mac some names differ: Recycle Bin is Trash, File Explorer is Finder.

---

## 1. Installing

**Windows**

1. Double-click **Jarvis-6.0.0-Windows-Setup.exe**. The window shows the version you're installing.
2. Windows SmartScreen may say "Windows protected your PC" because Jarvis isn't code-signed. Click **More info**, then **Run anyway**.
3. Click **Fast install**, or **Choose for myself** to pick who it's for, the folder, a desktop shortcut and starting with Windows.
4. Watch the progress, then click **Open Jarvis**.

If Jarvis is already installed, the same window updates it and keeps your data.

**Mac**

1. Unzip **Jarvis-6.0.0-Mac.zip** and drag **Jarvis** into **Applications**.
2. Open it. The first time, click **Done**, then go to **System Settings › Privacy & Security** and click **Open Anyway**.
3. macOS may ask to allow access to folders, to Finder (for the Trash) or to your local network (for your phone). Jarvis works without them, except for those features.

**Uninstalling:** on a Mac, turn off **Start Jarvis when I sign in**, quit Jarvis and move it to the Trash. On Windows, go to **Settings › Apps › Installed apps › Jarvis › Uninstall**. Your own files are never touched. Jarvis's history and settings stay in `%LOCALAPPDATA%\Jarvis`, and your backups stay where you saved them, so a reinstall picks up where you left off.

---

## 2. Finding your way around

The menu has nine places. **Files**, **This PC**, **Tools** and **Safety** open with tabs along the top; Jarvis remembers the tab you used last.

- **Ctrl + K** finds anything and understands short commands, for example `spent 450 on lunch`.
- The **bell** keeps the last notifications. The **sun or moon** switches between light and dark.
- **Settings › Look and sound** turns the sounds or the animations down or off.

### Library
Save prompts, skills, snippets, notes and links. **Import skills** finds every `SKILL.md` in a folder. Write `{{topic}}` in a prompt and Jarvis asks for it each time you press **Copy**. The star keeps an item at the top. **Export all** gives you a zip of plain `.md` files.

### Breaks (Tools)
Every 20 minutes of screen time the screen is covered for 30 seconds, then returns by itself. Change the time, the length or the style there. **Pause for 1 hour** is also in the tray menu.

### Extension changer (Files)
Pick a folder, choose the endings under **From** and the new one under **To**, check the preview, then **Change**. It renames; it doesn't convert. Undo is in **Safety › History**.

### Control (Windows)
- **Sound**: drag to change volume, click the speaker to mute, and use the menu on a device to make it the default or turn it off. *Apps* sets the volume of each program. *Bass and equalizer* needs Equalizer APO; Jarvis links to it.
- **Devices**: switch Bluetooth and connected devices on or off, remove USB drives safely, and change brightness. *Motherboard* shows the board, BIOS, processor and memory.
- **Wallpaper**: click a wallpaper to use it. With more than one monitor, choose which one first. **Put back my old wallpaper** returns to what you had before.
- **Tray**: **On taskbar** keeps an icon always visible. **Close** stops the program at once.
- **Power**: click an action, start a timer, or make a schedule. Before a planned shutdown a countdown appears with **Cancel** and **30 minutes later**. The tray menu of Jarvis can cancel it too.

## 3. Safety first — how Jarvis protects Windows

Before Jarvis touches a file, it checks which of four levels the file belongs to. It checks again at the exact moment the action runs.

| Level | What it covers | What Jarvis will do |
|---|---|---|
| **1 · Critical Windows files** | `C:\Windows`, System32, WinSxS, boot and recovery files, drive roots, and core folders such as Program Files or Downloads themselves | **Never** move, rename, recycle or delete them. There's no override. |
| **2 · Installed programs** | Program Files, ProgramData, AppData and plug-in folders | Names the app, warns you, and asks you to type *I UNDERSTAND*. Never touched by automatic tasks. |
| **3 · Personal files** | Desktop, Documents, Downloads, Pictures, Videos, Music, and folders you mark as personal | Allowed after your normal confirmation, and undoable. |
| **4 · Unknown or risky** | Anything Jarvis can't place, plus links/junctions and files marked as system files | Shows a risk warning and needs a ticked confirmation. Never automatic. |

The **Permanent Safety Lock** (Safety Guard page) is always on when Jarvis starts. Turning it off needs you to type *UNLOCK*, and it switches itself back on the next time Jarvis starts. Even with the lock off, Level 1 stays protected.

**Useful tools on the Safety Guard page:**
- **Check a path:** see exactly how Jarvis would treat any file or folder.
- **Mark a folder as personal:** for example `D:\Projects`. Other drives are Level 4 until you do this.
- **Your extra protections:** add a folder (say, tax records) at Level 1 so Jarvis never touches it.
- **Excluded from scans:** folders Jarvis should never look inside.

---

## 4. File Organizer

1. Choose a folder (Downloads by default) and how to organise it:
   - **My rules, then file type**
   - **File type** (Images, Videos, Documents, Creative Projects…)
   - **Date** (Year › Month)
   - **Extension**
2. Click **Preview**. Every file shows its exact destination.
   - **Renamed to avoid overwrite:** a file with the same name already exists there, so it'll be saved as "name (1)".
   - **Left in place:** partial downloads, files changed in the last 2 minutes, hidden and system files.
   - **Blocked:** anything the Safety Guard protects.
3. Click **Organise N files** and confirm.
4. Changed your mind? Click **Undo** on the result banner, or use History.

**Rules tab:** create rules such as *PDFs with "invoice" in the name → `Finance\{year}`*. The first matching rule wins. Destination tokens: `{category}` `{ext}` `{EXT}` `{year}` `{month}` `{monthname}` `{day}` `{date}`. Full paths like `D:\Footage\{year}` also work.

**Automatic tab:** keep a folder tidy hourly, every 6 hours, daily or weekly. This only works for personal (Level 3) folders and only moves top-level files. Every run appears in History with Undo.

---

## 5. Bulk Renamer

1. Choose a folder (with an optional filter like `*.mp4;*.mov`) or pick individual files.
2. Build the new names with these steps, which apply in order:
   1. **Find & replace** (plain text or regular expressions)
   2. **Remove** characters, digits, symbols, accents or (bracketed) text
   3. **Case**
   4. **Prefix / suffix** (tokens `{parent}`, `{ext}`)
   5. **Date** (modified, created or today; e.g. `yyyy-MM-dd`)
   6. **Numbering** (start, step, padding, position)
   7. **Extension** (keep, change case, replace or remove)
3. The preview updates as you type.
   - **Conflicts:** two files would get the same name, or the name is already taken.
   - **Invalid names:** names Windows doesn't allow, such as `CON` or a trailing dot.
   - Renaming stays blocked until both are fixed.
4. Click **Rename**. Swaps (A↔B) are handled safely. Undo is in History.

---

## 6. Cleanup Center

1. Tick what to look for:
   - Temporary files
   - App caches (browsers, Adobe Media Cache, graphics drivers)
   - Old downloads (old installers, abandoned partial downloads, archives you've already extracted)
   - Duplicates
   - Large files
   - Old files
   - Empty folders
   - Software leftovers
   - Recycle Bin
2. Click **Scan now**. Scanning only reads; nothing changes.
3. Review each tab. Every item shows its location, size, date, the reason it was flagged and its safety level.
   - **Duplicates** are found by identical content (SHA-256), or by name and size if you choose the quick mode. One copy in each set is marked **keep**.
   - **Large and old files** are never pre-selected.
4. Choose **Move to Recycle Bin** (default) or **Move to quarantine**, then **Clean selected**. Close browsers or Premiere Pro first if you're clearing their caches.
   - **Recycle Bin:** restore items from the Windows Recycle Bin.
   - **Quarantine:** restore items with **Undo** in History, or **Restore** on the Quarantine card.
   - **Permanent deletion** only happens when you explicitly empty the Recycle Bin or purge quarantine, and both need typed confirmation.

---

## 7. Storage Analyzer

Each drive shows used and free space plus a 90-day history graph. Click **Analyse** on a drive or choose any folder to see:
- the biggest sub-folders (click to drill down)
- the largest files
- space by file type and by extension

Analysis only reads.

---

## 8. PC Inventory

- **Scan now:** records every installed app (64-bit, 32-bit, per-user and, optionally, Microsoft Store apps). The first scan is the **baseline**.
- **Change history:** later scans record installs, uninstalls and version changes, each with its **evidence** and a **confidence** label:
  - **Confirmed:** Windows recorded it, either in the installed-apps list or the Windows Installer log (Jarvis also imports past MSI installs and removals from that log).
  - **Inferred:** Jarvis's own estimate.
- **Uninstalled:** apps whose Windows entry disappeared between two scans. Jarvis only calls an app uninstalled when that happens.
- **Find leftovers:** program-data folders no installed app claims. These are always inferences; review before removing.
- **Uninstall button:** launches the app's *official* uninstaller. Jarvis never deletes program files itself.

---

## 9. Startup Manager

Switch sign-in programs on or off, exactly like Task Manager does. Nothing is deleted, and Windows services are never changed.
- Entries that look important (security, audio/graphics drivers, OneDrive) ask before being disabled.
- "All users" entries need administrator rights. Use **Windows startup settings** if Jarvis can't change one.
- The **Start Jarvis with Windows** switch is at the top.

---

## 10. Plugin Manager

Click **Scan now** to inventory everything your creative apps load:
- After Effects and Premiere Pro plug-ins (`.aex`, `.prm`, shared MediaCore)
- After Effects scripts and ScriptUI panels
- CEP/UXP panels such as Motion Bro
- Photoshop plug-ins
- OFX plug-ins for DaVinci Resolve and others
- Fusion templates and scripts
- Resolve LUTs
- VST3/CLAP audio plug-ins
- presets and MOGRTs

You get the name, host app, type, version, vendor, size, date and location for each item.

- **Duplicate installs** (the same plug-in in two places) are flagged. They're a common cause of crashes and wrong versions loading.
- Adobe's and Blackmagic's own built-ins are hidden unless you tick **Include built-ins**.
- **Discover folders** searches Program Files for plug-ins in non-standard places. **Add folder** adds your own locations.
- **Export CSV** saves the filtered list in an Excel-friendly format.
- Nothing is ever modified or deleted.

---

## 11. Wireless Transfer and Voice Recorder (Android, no app needed)

**Connect**
1. Make sure the phone and PC are on the same Wi-Fi.
2. In Jarvis, open **Wireless Transfer** and click **Generate QR code**.
3. Scan the code with the phone's normal camera and open the link.
4. The first time, Chrome shows "Your connection is not private" because Jarvis uses its own certificate. Tap **Advanced › Proceed**. To remove this warning permanently, follow the optional certificate steps shown in Jarvis (install *Jarvis-Local-CA.crt* as a CA certificate). That certificate can only vouch for home-network addresses, never real websites.
5. Type the **6-digit PIN** shown on the PC. Five wrong PINs close the session.
6. The first time, Windows may ask whether Jarvis can use private networks. Choose **Allow**.

**Send files to the PC:** tap **Files**, **Photos & videos**, **A folder** or **Recordings**.
- Jarvis asks on the PC before accepting. You can allow all transfers for the session.
- Files of 1–5 GB are fine: they're sent in 8 MB pieces, each checked with SHA-256.
- If Wi-Fi drops, choose the same file again and it resumes where it stopped.
- Received files go to *Downloads\Jarvis Transfers* (changeable). Folders keep their structure. Nothing is ever overwritten or run.

**Send files to the phone:** in Jarvis, click **Files…** or **Folder…** under *Send to phone*. On the phone, open **From PC** and tap **Download**.
- Files under 300 MB are verified with SHA-256 after downloading.
- Folders arrive as a .zip.

**Record a voice-over**
1. On the phone, open **Record** and choose a format:
   - **WAV 24-bit:** best for editing; a genuine uncompressed WAV.
   - **WAV 16-bit**
   - **Compressed WebM/Opus**
2. Leave noise suppression and auto gain off for the most natural voice, unless you're in a noisy room.
3. Tap the red button. Use **Pause/Resume** as needed; the screen stays awake. Watch the level meter: "Too loud" means move the phone back a little.
4. Tap **Stop**, listen to the preview, then **Re-record** or **Send to PC**.
5. Recordings are saved as *Voice-over 2026-11-15 21-30-05 - your take name.wav* in *Music\Jarvis Voice-overs* (changeable).

On the PC, compressed recordings show a **Convert to WAV** button, which creates a 24-bit WAV beside the original. If recording in the browser doesn't work on your phone, tap **Choose a recording** to send a file from your phone's own recorder app.

**Security:** the transfer server only runs while a session is open.
- It's reachable only on your local network.
- It requires the one-time QR link plus the PIN.
- Sessions end after inactivity (15 minutes) or 2 hours, and you can end one any time with **End session**.

---

## 12. Quick Launcher

Add apps, folders, project files (optionally opened with a specific app version) and web links. Click a tile to open it. Pinned items also appear on the dashboard. Suggestions come from your Start menu and personal folders.

---

## 13. Backup & Restore

- **Jarvis data:** settings, history, inventory and the recordings list. It's backed up automatically every 7 days (keeping the last 8), and **Back up now** does it on demand. Jarvis also keeps 7 daily internal snapshots so it can repair its own database if it's ever damaged.
- **Files & folders:** pick folders and files, give the backup a name, and click **Create backup**.
  - Backups are ZIP files with a SHA-256 manifest.
  - Every backup is verified after it's created; use **Verify** to re-check later.
  - Windows system files are never included.
  - Tip: store backups on another drive.
- **Restore:**
  - **Files:** restore to the original locations or another folder. Identical files are skipped; different ones are restored as "name (restored)". Nothing is overwritten.
  - **Jarvis data:** replaces Jarvis's history and settings after you type *RESTORE*. Your current data is saved first.

---

## 14. History & Undo

Every organise, rename, cleanup and restore is written to History *before* it starts, so even a power cut leaves a record (interrupted operations are flagged on the next start). Click an operation to see every file. **Undo** moves files back where they were and skips any spot that's now occupied.

---

## 15. Settings

- **Appearance:** theme.
- **Start-up & tray:** start with Windows, show in the tray, keep running when the window closes.
- **Folders:** organizer default, transfers, recordings, backups and quarantine.
- **Cleanup thresholds**
- **Wireless Transfer:** port, time limits, file size limit, confirmation, WAV bit depth and file-name pattern.
- **History retention and automatic backups**
- **Database:** integrity check, snapshot, and open the data and log folders.

---

## 16. Finance

Personal and business money in BDT, USD and AUD: accounts, income, expenses, transfers, invoices with PDF, bills, recurring items, budgets and reports. Open **Finance** in the sidebar and use the switch at the top right for **Personal**, **Business** or **Both**. The full guide is in [FINANCE.md](FINANCE.md).

## 17. Updating Jarvis

Run the new `Jarvis-<version>-Windows-Setup.exe`. It closes Jarvis, keeps a copy of everything it replaces, upgrades your data, checks it and starts the new version, and it rolls back automatically if anything fails. See [UPDATING.md](UPDATING.md).

## 18. Troubleshooting

- **Check this PC:** run `"C:\…\Jarvis\Jarvis.exe" --selftest` in a terminal. It tests every Windows integration and prints PASS/FAIL.
- **Logs:** `%LOCALAPPDATA%\Jarvis\Logs`, or Settings › Data › Open logs.
- **Phone can't connect:**
  - Check both devices are on the same Wi-Fi, and that it isn't a guest network that isolates devices.
  - Allow Jarvis in Windows Firewall for private networks.
  - Make sure your Wi-Fi is set to *Private* in Windows (Settings › Network & internet › Wi-Fi › your network).
- **Microphone doesn't work on the phone:** allow microphone access for the site in Chrome (tap the icon left of the address). Installing the Jarvis certificate also helps. Or record with your phone's own app and send the file.
