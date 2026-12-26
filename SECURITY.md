# Security

**Reporting a problem.** Please use GitHub's private "Report a vulnerability" button (Security tab), not a public issue. Never attach your `jarvis.db`, a backup or a log: they hold personal data.

**How Jarvis protects you**

- The interface is served on `127.0.0.1` only, on a random port, with a secret that changes at every start.
- Wireless Transfer runs only while you keep a session open. It needs the QR code, a 6-digit PIN and your confirmation on the PC, over HTTPS.
- The certificate key for your phone is created on your PC and never leaves it.
- Windows and program files are guarded by the Safety Guard. File changes are journaled, so they can be undone.
- The Finance PIN hides Finance inside Jarvis. It is not encryption. Anyone who can sign in to your Windows account can read the database.
