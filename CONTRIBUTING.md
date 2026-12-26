# Contributing

You need Go 1.24 or newer. Everything else is in the repository; the interface has no build step.

```
go test ./...
go run ./cmd/jarvis -serve -data ./data     # prints a link to open in your browser
.\build.ps1                                  # builds the exe, the updater and the installer
```

- Always pass `-data` with a separate folder while developing, so your real data is never touched.
- Never edit a released database migration. Add a new one at the end of `internal/store/migrations.go`.
- Money is stored in whole minor units (paisa, cents), never in floating point.
- File changes go through `internal/fsops`, so they are checked by the Safety Guard and can be undone.
- Keep it offline: no CDN links, no trackers. New text should be short and plain.
- Use made-up data in tests, screenshots and issues.
