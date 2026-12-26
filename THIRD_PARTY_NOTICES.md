# Third-party notices

Jarvis is built from original code plus the open-source components below. Their full licence texts are included in the source package (`vendor/…/LICENSE` and `internal/api/web/vendor/LICENSE-*.txt`).

| Component | Used for | Licence |
|---|---|---|
| Go standard library (The Go Authors) | Program runtime | BSD-3-Clause |
| golang.org/x/sys (The Go Authors) | Windows API access | BSD-3-Clause |
| github.com/jchv/go-webview2 (John Chadwick) | Hosting the Microsoft Edge WebView2 window | MIT |
| github.com/jchv/go-winloader (John Chadwick) | Loading the WebView2 loader | ISC |
| github.com/ncruces/go-sqlite3 (Nuno Cruces) | SQLite database driver | MIT |
| SQLite (D. Richard Hipp and contributors) | Local database engine (embedded) | Public domain |
| github.com/tetratelabs/wazero (Tetrate) | Runs the embedded SQLite engine | Apache-2.0 |
| github.com/ncruces/julianday (Nuno Cruces) | Date handling for SQLite | MIT |
| github.com/skip2/go-qrcode (Tom Harwood) | QR codes for Wireless Transfer | MIT |
| Preact (Jason Miller and contributors) | Interface rendering | MIT |
| htm (Jason Miller) | Interface templates | Apache-2.0 |
| Lucide icons (Lucide contributors) | Interface icons | ISC |
| github.com/go-pdf/fpdf (Kurt Jung, Olivier Plathey and contributors) | Finance invoice and report PDFs | MIT |
| Noto Sans and Noto Sans Bengali (The Noto Project Authors) | Fonts embedded in Finance PDFs (subset) | SIL Open Font License 1.1 (`internal/finance/fonts/OFL.txt`) |
| Inter (The Inter Project Authors) | Text in the interface | SIL Open Font License 1.1 (`internal/api/web/fonts/Inter-LICENSE.txt`) |
| Ubuntu (Canonical Ltd.) | Headings in the interface | Ubuntu Font Licence 1.0 (`internal/api/web/fonts/Ubuntu-LICENCE.txt`) |
| Inno Setup (Jordan Russell, Martijn Laan) | Builds the installer (not shipped inside Jarvis) | Inno Setup licence |

The Jarvis icon was supplied by the owner.
Microsoft Edge WebView2 Runtime is part of Windows 11 and is not redistributed by Jarvis.
