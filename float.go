package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The floating window is this same program started again with --float, so a
// problem in its browser part can never stop the stream. It takes one command
// per line on its input and closes when the input ends. Its first line of
// output is "ready" or the reason it could not open.

type floatState struct {
	On      bool `json:"on"`
	Through bool `json:"through"` // clicks go to whatever is underneath
}

// floatPlace is what the window remembers for next time.
type floatPlace struct {
	X       int  `json:"x"`
	Y       int  `json:"y"`
	Size    int  `json:"size"`
	Through bool `json:"through"`
}

func readPlace(dir string) (p floatPlace) {
	b, err := os.ReadFile(filepath.Join(dir, "float.json"))
	if err != nil || json.Unmarshal(b, &p) != nil {
		return floatPlace{}
	}
	return p
}

func (p floatPlace) save(dir string) {
	b, _ := json.Marshal(p)
	writeFile(filepath.Join(dir, "float.json"), b)
}

func (a *app) setFloat(w http.ResponseWriter, r *http.Request) {
	var in floatState
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		fail(w, 400, "bad data")
		return
	}
	a.floating.Lock() // one change at a time
	defer a.floating.Unlock()
	a.mu.Lock()
	pipe := a.floatIn
	a.mu.Unlock()
	var err error
	switch {
	case in.On && pipe == nil:
		err = a.openFloat(in.Through)
	case in.On:
		_, err = fmt.Fprintf(pipe, "through %t\n", in.Through)
	case pipe != nil:
		pipe.Close()
		a.noteFloat(pipe, nil, false)
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.On && a.floatIn != nil {
		a.float.Through = in.Through
		a.send(map[string]any{"type": "float", "float": a.float})
	}
	reply(w, 200, a.float)
}

// noteFloat records a new window, or that one has gone, and tells the pages.
func (a *app) noteFloat(old, now io.WriteCloser, through bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.floatIn != old {
		return
	}
	a.floatIn = now
	a.float.On = now != nil
	if now != nil {
		a.float.Through = through
	}
	a.send(map[string]any{"type": "float", "float": a.float})
}

func (a *app) openFloat(through bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "--float", a.dir, fmt.Sprint(through))
	hideConsole(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the floating window could not start: %w", err)
	}
	first := make(chan string, 1)
	gone := make(chan struct{})
	go func() {
		line, _ := bufio.NewReader(out).ReadString('\n')
		first <- strings.TrimSpace(line)
		io.Copy(io.Discard, out)
		cmd.Wait()
		close(gone)
	}()
	select {
	case line := <-first:
		if line != "ready" {
			in.Close()
			if line == "" {
				line = "The floating window closed before it could open."
			}
			return errors.New(line)
		}
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		return errors.New("The floating window took too long to open.")
	}
	a.noteFloat(nil, in, through)
	go func() { <-gone; a.noteFloat(in, nil, false) }()
	return nil
}
