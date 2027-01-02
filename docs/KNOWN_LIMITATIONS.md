# Known limitations

Jarvis 6.0.0. These are the honest edges of what Jarvis can do, and why.

## Control (sound, devices, wallpaper, tray, power)

- **Windows only.**
- **The equalizer needs Equalizer APO**, a free program that changes sound for all of Windows. Windows has no equalizer of its own that Jarvis could use.
- **Jarvis can't switch on a computer that is fully off.** It can wake it from sleep or hibernation. Some BIOS settings (often called *Resume by alarm*) can start it from off.
- **Schedules run while Jarvis is open or in the tray.** A missed shutdown is skipped, not done late.
- **Turning devices off needs administrator permission**, so Windows asks each time.
- **Wallpaper Engine must be running** to change its wallpapers. Its playlists aren't remembered by *Put back my old wallpaper*.
- **Closing a tray program ends it at once**, like Task Manager. Parts of Windows can't be closed.

## Mac

- **New and lightly used.** The Mac version is built and tested without a person clicking through every page on a Mac. Please report problems.
- **Not registered with Apple.** The first time, you allow it in System Settings › Privacy & Security.
- **Opens in a browser window** (Chrome, Edge or Brave without the browser's buttons, otherwise Safari). There is no menu bar icon.
- **Breaks** appear as a message and inside the Jarvis window. They don't cover the screen.
- **Not included:** startup programs, creative plug-ins, leftovers of removed apps, and Undo for items in the Trash (put them back from the Trash).

## Breaks

- **Windows can't unlock itself.** With *Lock Windows* you sign in again after each break. The default covers the screen instead and gives it back by itself.
- **It is a reminder, not a lock.** The Windows key and Ctrl + Alt + Del still work during a break.
- Breaks run while Jarvis is open or in the tray.

## Sharing between Personal and Business

- What one side owes the other is worked out per currency, from entries paid with the other side's account.
- Invoice payments stay in Business, and bill payments follow their bill. They can't be moved on their own.

## Wireless Transfer

- **First-time certificate warning.** Chrome shows a "not private" warning on first use because Jarvis uses its own certificate. Tap Advanced › Proceed, or install the Jarvis certificate (optional) to remove it.
- **Large downloads to the phone.** Downloads over 300 MB are handed to Chrome's download manager. If the certificate isn't installed, Chrome on Android sometimes refuses those downloads; installing the certificate fixes this. Smaller files are always downloaded and verified inside the page.
- **Firewall.** Windows Firewall must allow Jarvis on private networks. All-users installs can add the rule automatically; per-user installs rely on Windows asking the first time.
- **Network setup.** Guest Wi-Fi or "client isolation" networks block phone-to-PC connections.
- **Very long WAV recordings.** Recordings are buffered in the phone's browser until you stop. Takes over about 60 minutes may hit memory limits on some phones, and Jarvis warns you near that point. For long sessions, record in shorter takes or use the compressed format.
- **Converting to WAV.** "Convert to WAV" uses the Windows WebView2 audio decoder (WebM/Opus, AAC/M4A, MP3) and resamples to 48 kHz.

## Inventory

- **Uninstall events.** These are recorded from the moment Jarvis's first scan runs; the only earlier history comes from the Windows Installer (MSI) event log. Apps that never registered with Windows (portable apps) can't be tracked.
- **Install dates.** These come from the app's own registry entry; some apps don't provide one, and Jarvis shows "unknown".
- **Leftover detection** is name-based inference. Driver and vendor folders (Intel, NVIDIA, AMD, Realtek, OEM tools) are deliberately skipped to avoid false alarms.

## Startup Manager

- **Startup impact.** Windows doesn't let other apps read Task Manager's "startup impact" figure, so Jarvis shows the program size instead.
- **Scheduled tasks and Windows services** aren't shown in Startup Manager. Services are never modified, as the brief requires. Use Task Scheduler or the Services app for those.
- **All-users entries** need administrator rights.

## Cleanup

- **Windows' own system areas.** Windows Temp, Windows Update cache, thumbnail cache and Windows Error Reporting are inside protected Windows folders (Level 1), so Jarvis doesn't clean them. Use Windows Storage Sense for those.
- **Recycle Bin restores.** Items sent to the Recycle Bin are restored from the Recycle Bin, not with Jarvis's Undo. Quarantine is fully undoable inside Jarvis.
- **Cross-drive quarantine.** Moving files from another drive into quarantine copies them, verifies the copy and then removes the original, so it takes time for very large files. Prefer the Recycle Bin for those.

## Plugin Manager

- **Read-only by design.** Jarvis never modifies plug-ins.
- **Versions** come from the plug-in's version resource or bundle Info.plist; some plug-ins don't include one.
- **Plug-in folders set inside a host app's own preferences** (custom VST or OFX paths) aren't read from those preferences; add them as custom locations, or use **Discover folders**.

## General

- **Unsigned app.** Jarvis isn't code-signed, so SmartScreen shows "Windows protected your PC" the first time. Click More info › Run anyway. Code-signing needs a paid certificate.
- **Background tasks.** Automatic organisation and automatic backups run while Jarvis is open or in the tray, not as a Windows service.
- **Microsoft Store app names** come from package identifiers, so a few names look technical (for example "Windows Calculator").

## Finance

- **Cash basis, not double-entry.** Income and expenses count when money moves. There's no balance sheet, accruals, depreciation, inventory or tax filing. The net result is a cash result, not accrual profit. Export reports to Excel for an accountant.
- **Bangla text in PDF invoices.** The PDF engine (go-pdf/fpdf) can't shape Bengali script, so Bangla words appear with detached vowel signs. Amounts with ৳ print correctly. The invoice editor warns when Bangla text is used. On-screen Bangla text is unaffected.
- **Printing** opens the PDF in your PDF viewer (for example Edge), where you print. Jarvis doesn't send PDFs to a printer directly.
- **Exchange rates** come from free public services (open.er-api.com, with a fallback). They're mid-market reference rates, not your bank's rate. Enter the actual amount from your statement when it matters.
- **Three currencies.** BDT, USD and AUD only.
- **Invoices are not e-mailed.** Download or save the PDF and attach it to your e-mail.
- **The Finance PIN is not encryption.** It hides Finance inside Jarvis. The database is protected by your Windows account, as for the rest of Jarvis.
- **Jarvis's app backup** (Backup & Restore page) includes the finance records but not the receipt files. Finance's own backups include both.

## Updater

- **Whole-program package.** The update carries the full `Jarvis.exe` (compressed) rather than a binary patch; see UPDATING.md for why.
- **No automatic download.** Jarvis doesn't check the internet for updates; you run the update file you receive.
