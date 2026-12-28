package main

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
)

// Microphone and camera go straight from the phone to the OBS page over WebRTC.
// This file only introduces the two sides to each other: who is sending what,
// and the connection messages they exchange. No sound or video passes through.

// A connected page. Role "" gets everything; "send" (phone) and "watch"
// (OBS camera and microphone pages) skip the constant face updates.
type sub struct {
	ch       chan []byte
	id, role string
}

type source struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // mic or cam
	Rev  int    `json:"rev"`
}

var pageID = regexp.MustCompile(`^[0-9a-f]{12}$`)

func (a *app) subByID(id string) *sub { // a.mu held
	for s := range a.subs {
		if s.id == id && id != "" {
			return s
		}
	}
	return nil
}

func (a *app) dropSource(id, kind string) bool { // a.mu held; kind "" means all
	kept := []source{}
	for _, s := range a.sources {
		if s.ID != id || (kind != "" && s.Kind != kind) {
			kept = append(kept, s)
		}
	}
	changed := len(kept) != len(a.sources)
	a.sources = kept
	return changed
}

func (a *app) sendSources() { a.send(map[string]any{"type": "media", "sources": a.sources}) }

// setMedia: a phone starts or stops offering its microphone or camera. The one
// started last is the one OBS uses.
func (a *app) setMedia(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Kind string
		On       bool
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || (in.Kind != "mic" && in.Kind != "cam") {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.subByID(in.ID) == nil {
		fail(w, 409, "not connected yet")
		return
	}
	a.dropSource(in.ID, in.Kind)
	if in.On {
		a.rev++
		a.sources = append(a.sources, source{in.ID, in.Kind, a.rev})
	}
	a.sendSources()
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *app) signal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To, From string
		Data     json.RawMessage
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in) != nil || !pageID.MatchString(in.From) || len(in.Data) == 0 {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.subByID(in.To)
	if s == nil {
		fail(w, 404, "that page is gone")
		return
	}
	b, _ := json.Marshal(map[string]any{"type": "signal", "from": in.From, "data": in.Data})
	select {
	case s.ch <- b:
	default: // the watching page asks again after a few seconds
	}
	reply(w, 200, map[string]bool{"ok": true})
}
