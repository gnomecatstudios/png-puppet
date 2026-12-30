package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// follow keeps the puppet up to date from the main program, like web/stage.js
// does for OBS.
func (p *floatPuppet) follow(home string) {
	for ; ; time.Sleep(time.Second) {
		p.listen(home)
		p.mu.Lock()
		p.face = face{}
		p.mu.Unlock()
	}
}

func (p *floatPuppet) listen(home string) {
	r, err := http.Get(home + "/api/events")
	if err != nil {
		return
	}
	defer r.Body.Close()
	in := bufio.NewScanner(r.Body)
	in.Buffer(nil, 1<<20)
	version := 0
	for in.Scan() {
		data, ok := strings.CutPrefix(in.Text(), "data: ")
		if !ok {
			continue
		}
		var m struct {
			Type    string
			ID      string
			Pin     string
			Phone   bool
			On      bool
			Version int
			Face    face
		}
		if json.Unmarshal([]byte(data), &m) != nil {
			continue
		}
		if m.Type == "hello" || m.Type == "state" && m.Version != version {
			version = p.fetch(home)
		}
		p.mu.Lock()
		switch {
		case m.Type == "hello":
			p.pin = m.Pin
		case m.Type == "pin":
			p.pin = m.ID
		case m.Type == "face":
			p.face = m.Face
		case m.Type == "phone" && !m.On:
			p.face = face{}
		}
		p.mu.Unlock()
	}
}

func (p *floatPuppet) fetch(home string) int {
	r, err := http.Get(home + "/api/state")
	if err != nil {
		return 0
	}
	defer r.Body.Close()
	var s struct {
		Version int
		Config  *puppetConfig
	}
	if json.NewDecoder(r.Body).Decode(&s) != nil {
		return 0
	}
	p.setConfig(s.Config)
	return s.Version
}
