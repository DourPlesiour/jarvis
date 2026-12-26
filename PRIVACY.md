# Privacy

Jarvis has no account, no telemetry and no cloud. Everything stays in `%LOCALAPPDATA%\Jarvis` on your PC, plus the backup folder you choose.

**The only internet request:** Finance downloads public exchange rates (open.er-api.com, with fallbacks). Nothing about you is sent. Turn it off by entering your own rates in Finance › Settings.

**Camera and microphone:** to avoid interrupting a call, breaks ask Windows *whether* a camera or microphone is in use. Jarvis never listens to or sees anything itself. The voice recorder records on your phone, only when you press record.

**Before you publish a fork:** `.gitignore` leaves out databases, keys, logs, backups and built programs. Your data folder is outside this repository, so keep it there.
