package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// An ad-hoc signature ties the program, its Info.plist and its resources
// together. Without it macOS calls a downloaded app "damaged". This writes what
// `codesign --sign -` would, so no Mac is needed to build.

const (
	lcSegment64     = 0x19
	lcCodeSignature = 0x1d
	hashPage        = 4096
)

var le, be = binary.LittleEndian, binary.BigEndian

type machO struct {
	linkedit, sigCmd      int // offsets of the load commands
	textOff, textSize     uint64
	cmdsEnd, firstSection int
}

func parse(b []byte) (m machO, err error) {
	if len(b) < 32 || le.Uint32(b) != 0xfeedfacf {
		return m, errors.New("not a 64-bit Mac program")
	}
	m.firstSection = len(b)
	p := 32
	for range le.Uint32(b[16:]) {
		cmd, size := le.Uint32(b[p:]), int(le.Uint32(b[p+4:]))
		switch cmd {
		case lcSegment64:
			switch name := string(bytes.TrimRight(b[p+8:p+24], "\x00")); name {
			case "__LINKEDIT":
				m.linkedit = p
			case "__TEXT":
				m.textOff, m.textSize = le.Uint64(b[p+40:]), le.Uint64(b[p+48:])
			}
			for i := range int(le.Uint32(b[p+64:])) {
				if off := int(le.Uint32(b[p+72+i*80+48:])); off > 0 && off < m.firstSection {
					m.firstSection = off
				}
			}
		case lcCodeSignature:
			m.sigCmd = p
		}
		p += size
	}
	m.cmdsEnd = p
	if m.linkedit == 0 {
		return m, errors.New("no __LINKEDIT")
	}
	return m, nil
}

// sign returns the program with a new ad-hoc signature.
func sign(b []byte, id string, plist, resources []byte) ([]byte, error) {
	b = bytes.Clone(b)
	m, err := parse(b)
	if err != nil {
		return nil, err
	}
	if m.sigCmd != 0 { // replace the linker's own signature
		b = b[:le.Uint32(b[m.sigCmd+8:])]
	} else {
		if m.cmdsEnd+16 > m.firstSection {
			return nil, errors.New("no room for the signature command")
		}
		m.sigCmd = m.cmdsEnd
		le.PutUint32(b[m.sigCmd:], lcCodeSignature)
		le.PutUint32(b[m.sigCmd+4:], 16)
		le.PutUint32(b[16:], le.Uint32(b[16:])+1)
		le.PutUint32(b[20:], le.Uint32(b[20:])+16)
	}
	for len(b)%16 != 0 {
		b = append(b, 0)
	}
	limit := len(b)
	size := len(signature(b, m, id, plist, resources)) // the length doesn't depend on the hashes
	le.PutUint32(b[m.sigCmd+8:], uint32(limit))
	le.PutUint32(b[m.sigCmd+12:], uint32(size))
	start := le.Uint64(b[m.linkedit+40:])
	fileSize := uint64(limit+size) - start
	le.PutUint64(b[m.linkedit+48:], fileSize)
	le.PutUint64(b[m.linkedit+32:], (fileSize+0x3fff)&^0x3fff)
	return append(b, signature(b, m, id, plist, resources)...), nil
}

// signature builds the signature for everything in b.
func signature(b []byte, m machO, id string, plist, resources []byte) []byte {
	requirements := be.AppendUint32(be.AppendUint32(be.AppendUint32(nil, 0xfade0c01), 12), 0)
	cms := be.AppendUint32(be.AppendUint32(nil, 0xfade0b01), 8)

	const head, special = 88, 3
	pages := (len(b) + hashPage - 1) / hashPage
	identOff := head
	hashOff := identOff + len(id) + 1 + special*32
	cd := make([]byte, hashOff+pages*32)
	for i, v := range []uint32{0xfade0c02, uint32(len(cd)), 0x20400, 0x2, uint32(hashOff), uint32(identOff), special, uint32(pages), uint32(len(b))} {
		be.PutUint32(cd[i*4:], v)
	}
	cd[36], cd[37], cd[39] = 32, 2, 12 // SHA-256, 4 KB pages
	be.PutUint64(cd[64:], m.textOff)
	be.PutUint64(cd[72:], m.textSize)
	be.PutUint64(cd[80:], 1) // main program
	copy(cd[identOff:], id)
	for i, x := range [][]byte{plist, requirements, resources} {
		h := sha256.Sum256(x)
		copy(cd[hashOff-(i+1)*32:], h[:])
	}
	for i := range pages {
		h := sha256.Sum256(b[i*hashPage : min((i+1)*hashPage, len(b))])
		copy(cd[hashOff+i*32:], h[:])
	}

	blobs := []struct {
		slot uint32
		data []byte
	}{{0, cd}, {2, requirements}, {0x10000, cms}}
	off := 12 + 8*len(blobs)
	total := off
	for _, x := range blobs {
		total += len(x.data)
	}
	out := be.AppendUint32(be.AppendUint32(be.AppendUint32(nil, 0xfade0cc0), uint32(total)), uint32(len(blobs)))
	for _, x := range blobs {
		out = be.AppendUint32(be.AppendUint32(out, x.slot), uint32(off))
		off += len(x.data)
	}
	for _, x := range blobs {
		out = append(out, x.data...)
	}
	for len(out)%16 != 0 {
		out = append(out, 0)
	}
	return out
}

// verify reads a signed program back and checks every hash.
func verify(b, plist, resources []byte) error {
	m, err := parse(b)
	if err != nil {
		return err
	}
	if m.sigCmd == 0 {
		return errors.New("not signed")
	}
	limit, size := int(le.Uint32(b[m.sigCmd+8:])), int(le.Uint32(b[m.sigCmd+12:]))
	if limit+size != len(b) || le.Uint64(b[m.linkedit+40:])+le.Uint64(b[m.linkedit+48:]) != uint64(len(b)) {
		return errors.New("the signature isn't at the end")
	}
	if le.Uint64(b[m.linkedit+32:]) < le.Uint64(b[m.linkedit+48:]) {
		return errors.New("__LINKEDIT is too small in memory")
	}
	s := b[limit:]
	if be.Uint32(s) != 0xfade0cc0 {
		return errors.New("no signature")
	}
	cd := s[be.Uint32(s[16:]):]
	hashes, n := int(be.Uint32(cd[16:])), int(be.Uint32(cd[28:]))
	if int(be.Uint32(cd[32:])) != limit || n != (limit+hashPage-1)/hashPage {
		return errors.New("wrong length")
	}
	for i := range n {
		if h := sha256.Sum256(b[i*hashPage : min((i+1)*hashPage, limit)]); !bytes.Equal(h[:], cd[hashes+i*32:hashes+i*32+32]) {
			return fmt.Errorf("page %d differs", i)
		}
	}
	for i, x := range map[int][]byte{1: plist, 3: resources} {
		if h := sha256.Sum256(x); !bytes.Equal(h[:], cd[hashes-i*32:hashes-i*32+32]) {
			return fmt.Errorf("special slot %d differs", i)
		}
	}
	return nil
}

// codeResources lists the other files of the app with their hashes.
func codeResources(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	b64 := base64.StdEncoding.EncodeToString
	var b strings.Builder
	b.WriteString(plistHead + "<dict>\n\t<key>files</key>\n\t<dict>\n")
	for _, n := range names {
		h := sha1.Sum(files[n])
		b.WriteString("\t\t<key>" + n + "</key>\n\t\t<data>" + b64(h[:]) + "</data>\n")
	}
	b.WriteString("\t</dict>\n\t<key>files2</key>\n\t<dict>\n")
	for _, n := range names {
		h := sha256.Sum256(files[n])
		b.WriteString("\t\t<key>" + n + "</key>\n\t\t<dict>\n\t\t\t<key>hash2</key>\n\t\t\t<data>" + b64(h[:]) + "</data>\n\t\t</dict>\n")
	}
	b.WriteString("\t</dict>\n" + rules + "</dict>\n</plist>\n")
	return []byte(b.String())
}

// rules are the standard ones that codesign writes.
var rules = func() string {
	type rule struct {
		re     string
		weight string
		flag   string
	}
	write := func(key string, list []rule) string {
		var b strings.Builder
		b.WriteString("\t<key>" + key + "</key>\n\t<dict>\n")
		for _, r := range list {
			b.WriteString("\t\t<key>" + r.re + "</key>\n")
			if r.weight == "" && r.flag == "" {
				b.WriteString("\t\t<true/>\n")
				continue
			}
			b.WriteString("\t\t<dict>\n")
			if r.flag != "" {
				b.WriteString("\t\t\t<key>" + r.flag + "</key>\n\t\t\t<true/>\n")
			}
			if r.weight != "" {
				b.WriteString("\t\t\t<key>weight</key>\n\t\t\t<real>" + r.weight + "</real>\n")
			}
			b.WriteString("\t\t</dict>\n")
		}
		b.WriteString("\t</dict>\n")
		return b.String()
	}
	return write("rules", []rule{{"^Resources/", "", ""}, {`^Resources/.*\.lproj/`, "1000", "optional"}, {`^Resources/.*\.lproj/locversion.plist$`, "1100", "omit"},
		{`^Resources/Base\.lproj/`, "1010", ""}, {"^version.plist$", "", ""}}) +
		write("rules2", []rule{{`.*\.dSYM($|/)`, "11", ""}, {`^(.*/)?\.DS_Store$`, "2000", "omit"},
			{`^(Frameworks|SharedFrameworks|PlugIns|Plug-ins|XPCServices|Helpers|MacOS|Library/(Automator|Spotlight|LoginItems))/`, "10", "nested"},
			{"^.*", "", ""}, {`^Info\.plist$`, "20", "omit"}, {`^PkgInfo$`, "20", "omit"}, {"^Resources/", "20", ""},
			{`^Resources/.*\.lproj/`, "1000", "optional"}, {`^Resources/.*\.lproj/locversion.plist$`, "1100", "omit"}, {`^Resources/Base\.lproj/`, "1010", ""},
			{`^[^/]+$`, "10", "nested"}, {`^embedded\.provisionprofile$`, "20", ""}, {`^version\.plist$`, "20", ""}})
}()
