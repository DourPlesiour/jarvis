module jarvis

go 1.24.0

replace (
	golang.org/x/crypto => ../deps/x/stub-crypto
	golang.org/x/sync => ../deps/x/stub-sync
	golang.org/x/sys => ../deps/x/sys
	golang.org/x/text => ../deps/x/stub-text
	lukechampine.com/adiantum => ../deps/x/stub-adiantum
)

require (
	github.com/go-pdf/fpdf v0.9.0
	github.com/ncruces/go-sqlite3 v0.32.0
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	golang.org/x/sys v0.41.0
)

require (
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808 // indirect
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	github.com/tetratelabs/wazero v1.11.0 // indirect
)
