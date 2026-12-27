package instance

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecondStartReachesTheFirst(t *testing.T) {
	dir, err := os.MkdirTemp("", "ji") // short: socket paths have a length limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	p := Path(dir)
	if Send(p, "show") == nil {
		t.Fatal("nothing runs yet")
	}
	os.WriteFile(filepath.Join(dir, "jarvis.sock"), []byte("left over"), 0o600)
	got := make(chan string, 4)
	stop, err := Listen(p, func(c string) { got <- c })
	if err != nil {
		t.Skip("no local sockets here: ", err)
	}
	if err := Send(p, "show"); err != nil {
		t.Fatal(err)
	}
	if c := <-got; c != "show" {
		t.Fatal(c)
	}
	Send(p, "format disk")
	if len(got) != 0 {
		t.Fatal("unknown commands must be ignored")
	}
	if _, err := Listen(p, func(string) {}); err == nil {
		t.Fatal("two copies")
	}
	stop()
	if Send(p, "show") == nil {
		t.Fatal("still running")
	}
}
