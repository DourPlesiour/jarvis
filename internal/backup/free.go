package backup

import "jarvis/internal/winx"

func winxFree(dir string) uint64 { return winx.FreeBytes(dir) }
