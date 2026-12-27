package main

import (
	"bytes"
	"debug/macho"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSignBothChips(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	os.WriteFile(src, []byte("package main\nfunc main() { println(1) }\n"), 0o644)
	plist, seal := infoPlist("1.2.3"), codeResources(map[string][]byte{"Resources/a": []byte("x")})
	var parts [][]byte
	for _, arch := range []string{"amd64", "arm64"} {
		bin := filepath.Join(dir, arch)
		cmd := exec.Command("go", "build", "-o", bin, src)
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH="+arch, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("can't build for %s here: %s", arch, out)
		}
		b, _ := os.ReadFile(bin)
		s, err := sign(b, "app.test", plist, seal)
		if err != nil {
			t.Fatal(arch, err)
		}
		if err := verify(s, plist, seal); err != nil {
			t.Fatal(arch, err)
		}
		if err := verify(s, append(plist, ' '), seal); err == nil {
			t.Fatal("a changed Info.plist must be noticed")
		}
		bad := bytes.Clone(s)
		bad[5000] ^= 1
		if err := verify(bad, plist, seal); err == nil {
			t.Fatal("a changed program must be noticed")
		}
		again, err := sign(s, "app.test", plist, seal)
		if err != nil || !bytes.Equal(again, s) {
			t.Fatal("signing twice must give the same file")
		}
		parts = append(parts, s)
	}
	f, err := macho.NewFatFile(bytes.NewReader(universal(parts)))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Arches) != 2 || f.Arches[0].Cpu != macho.CpuAmd64 || f.Arches[1].Cpu != macho.CpuArm64 {
		t.Fatalf("%+v", f.Arches)
	}
	for i, a := range f.Arches {
		if a.Offset%16384 != 0 || int(a.Size) != len(parts[i]) || a.Section("__text") == nil {
			t.Fatalf("part %d: %+v", i, a.FatArchHeader)
		}
	}
}
