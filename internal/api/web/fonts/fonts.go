// Package fonts holds the interface fonts, so the installer can use the same ones.
package fonts

import _ "embed"

//go:embed inter-latin-wght-normal.woff2
var Inter []byte

//go:embed ubuntu-latin-500-normal.woff2
var Ubuntu []byte
