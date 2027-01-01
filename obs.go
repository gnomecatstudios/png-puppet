package main

import (
	"encoding/json"
	"io"
	"net/http"
)

// Ending the stream. OBS lets a browser source control it when the source's
// "Page permissions" allow that, so the PNG Puppet pages inside OBS report
// what they see (web/obs.js) and one of them is asked to end the stream.

// obsState is what one page inside OBS reports, or all of them together.
type obsState struct {
	Streaming bool `json:"streaming"`
	Allowed   bool `json:"allowed"` // may end the stream
}

func (a *app) obs() (all obsState) { // a.mu held
	for s := range a.subs {
		if s.id != "" && s.obs.Streaming {
			all.Streaming = true
			all.Allowed = all.Allowed || s.obs.Allowed
		}
	}
	return all
}

func (a *app) sendObs() { // a.mu held
	if now := a.obs(); now != a.lastObs {
		a.lastObs = now
		a.send(map[string]any{"type": "obs", "obs": now, "locked": a.locked})
	}
}

// setObs: a page inside OBS tells whether OBS is streaming.
func (a *app) setObs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string
		obsState
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.subByID(in.ID)
	if s == nil {
		fail(w, 409, "not connected yet")
		return
	}
	s.obs = in.obsState
	a.sendObs()
	reply(w, 200, map[string]bool{"ok": true})
}

// endStream asks one page inside OBS to end the stream. The page reports back
// through setObs once OBS has stopped.
func (a *app) endStream(w http.ResponseWriter, r *http.Request) {
	if !a.mayEnd(w, r) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	b, _ := json.Marshal(map[string]string{"type": "endstream"})
	full := false
	for s := range a.subs {
		if s.id == "" || !s.obs.Streaming || !s.obs.Allowed {
			continue
		}
		select {
		case s.ch <- b:
			reply(w, 200, map[string]bool{"ok": true})
			return
		default: // this page is stuck, try another
			full = true
		}
	}
	switch {
	case full:
		fail(w, 503, "OBS isn't answering. End the stream in OBS.")
	case a.obs().Streaming:
		fail(w, 403, "OBS doesn't allow PNG Puppet to end the stream yet.")
	default:
		fail(w, 409, "OBS isn't streaming.")
	}
}
