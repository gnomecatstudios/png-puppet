package main

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Microphone and camera go straight from the phone to the OBS page over WebRTC.
// This file only introduces the two sides to each other: who is sending what,
// and the connection messages they exchange. No sound or video passes through.

// A connected page. Role "" gets everything; "send" (phone) and "watch"
// (OBS camera and microphone pages) skip the constant face updates.
type sub struct {
	ch       chan []byte
	id, role string
	obs      obsState // only from pages inside OBS
}

type source struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // mic or cam
	Rev  int    `json:"rev"`
	// Cameras only.
	Slot int    `json:"slot,omitempty"` // its number, kept when it reconnects
	Name string `json:"name,omitempty"`
	Flip bool   `json:"flip,omitempty"` // upside down
	// landscape or portrait, or empty for whatever the phone sends
	Shape string `json:"shape,omitempty"`
	Face  bool   `json:"face,omitempty"` // also tracking a face, so it shows one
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

func (a *app) camera(slot int) *source { // a.mu held
	for i := range a.sources {
		if s := &a.sources[i]; s.Kind == "cam" && s.Slot == slot && slot != 0 {
			return s
		}
	}
	return nil
}

// pickLive decides what /camera shows. The chosen camera wins whenever it is
// there. If it drops out, the newest table camera stands in. A camera that is
// tracking a face is never picked by itself, so a lost connection can't put
// someone's real face on screen.
func (a *app) pickLive() { // a.mu held
	if a.camera(a.want) != nil {
		a.live = a.want
		return
	}
	if a.camera(a.live) != nil {
		return
	}
	a.live = 0
	for _, s := range a.sources {
		if s.Kind == "cam" && !s.Face {
			a.live = s.Slot
		}
	}
	if a.want == 0 {
		a.want = a.live
	}
}

func (a *app) sendSources() { // a.mu held
	a.pickLive()
	a.send(map[string]any{"type": "media", "sources": a.sources, "live": a.live})
}

// slotFor gives a phone its camera number: the one it had, else the one it
// remembers if that is free, else the lowest free one.
func (a *app) slotFor(dev string, ask int) int { // a.mu held
	if n := a.slots[dev]; n != 0 {
		return n
	}
	used := map[int]bool{}
	for _, n := range a.slots {
		used[n] = true
	}
	n := ask
	if n < 1 || n > 99 || used[n] {
		for n = 1; used[n]; n++ {
		}
	}
	a.slots[dev] = n
	return n
}

func cameraName(s string) string {
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), 30)])
}

func cameraShape(s string) string {
	if s == "landscape" || s == "portrait" {
		return s
	}
	return ""
}

// setMedia: a phone starts or stops offering its microphone or camera. For
// microphones, the one started last is the one OBS uses.
func (a *app) setMedia(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Kind, Dev, Name, Shape string
		On, Flip, Face, Choose     bool
		Slot                       int
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || (in.Kind != "mic" && in.Kind != "cam") ||
		(in.Kind == "cam" && in.On && !pageID.MatchString(in.Dev)) {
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
	slot := 0
	if in.On {
		a.rev++
		s := source{ID: in.ID, Kind: in.Kind, Rev: a.rev}
		if in.Kind == "cam" {
			slot = a.slotFor(in.Dev, in.Slot)
			if old := a.camera(slot); old != nil {
				a.dropSource(old.ID, "cam") // the same phone reloaded its page
			}
			s.Slot, s.Name, s.Flip, s.Face = slot, cameraName(in.Name), in.Flip, in.Face
			s.Shape = cameraShape(in.Shape)
			if in.Choose {
				a.want = slot
			}
		}
		a.sources = append(a.sources, s)
	}
	a.sendSources()
	reply(w, 200, map[string]int{"slot": slot})
}

// setCamera renames a camera or changes how its picture is turned, without reconnecting it.
func (a *app) setCamera(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name, Shape string
		Flip            bool
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.sources {
		if s := &a.sources[i]; s.ID == in.ID && s.Kind == "cam" {
			s.Name, s.Flip, s.Shape = cameraName(in.Name), in.Flip, cameraShape(in.Shape)
			a.sendSources()
		}
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// setLive switches /camera to another camera.
func (a *app) setLive(w http.ResponseWriter, r *http.Request) {
	var in struct{ Slot int }
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.camera(in.Slot) == nil {
		fail(w, 404, "That camera isn't connected.")
		return
	}
	a.want = in.Slot
	a.sendSources()
	reply(w, 200, map[string]int{"live": a.live})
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
