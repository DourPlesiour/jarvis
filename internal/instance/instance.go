// Package instance lets a second start of Jarvis talk to the copy that is
// already running. The Mac version uses it: clicking the app again opens the
// window, and quitting is asked for politely.
package instance

import (
	"bufio"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Path is the socket inside the data folder. Only your user account can open it.
func Path(dataDir string) string { return filepath.Join(dataDir, "jarvis.sock") }

// Listen answers other starts until close is called. handle gets "show" or
// "quit" and returns quickly.
func Listen(path string, handle func(cmd string)) (close func(), err error) {
	if Send(path, "ping") == nil {
		return nil, errors.New("Jarvis is already running")
	}
	os.Remove(path) // left over after a crash
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				line, err := bufio.NewReader(c).ReadString('\n')
				if err != nil {
					return
				}
				cmd := strings.TrimSpace(line)
				if cmd == "show" || cmd == "quit" {
					handle(cmd)
				}
				c.Write([]byte("ok\n"))
			}()
		}
	}()
	return func() { ln.Close(); os.Remove(path) }, nil
}

// Send gives the running copy a command. An error means nothing is running.
func Send(path, cmd string) error {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte(cmd + "\n")); err != nil {
		return err
	}
	if a, err := bufio.NewReader(c).ReadString('\n'); err != nil || strings.TrimSpace(a) != "ok" {
		return errors.New("no answer")
	}
	return nil
}
