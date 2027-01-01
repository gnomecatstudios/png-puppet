package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEndStream(t *testing.T) {
	page := func(id string) *sub { return &sub{id: id, ch: make(chan []byte, 8)} }
	stage, camera, phone := page("aaaaaaaaaaaa"), page("bbbbbbbbbbbb"), page("cccccccccccc")
	a := &app{subs: map[*sub]bool{stage: true, camera: true, phone: true}}
	post := func(h http.HandlerFunc, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", body, w.Code, want)
		}
	}
	asked := func(s *sub) (n int) {
		for len(s.ch) > 0 {
			if strings.Contains(string(<-s.ch), "endstream") {
				n++
			}
		}
		return n
	}
	post(a.endStream, "", 409) // not streaming
	post(a.setObs, `{"id":"dddddddddddd","streaming":true}`, 409)
	post(a.setObs, `{"id":"aaaaaaaaaaaa","streaming":true}`, 200)
	post(a.endStream, "", 403) // streaming, but not allowed
	post(a.setObs, `{"id":"bbbbbbbbbbbb","streaming":true,"allowed":true}`, 200)
	if a.obs() != (obsState{true, true}) {
		t.Errorf("one allowed page is enough, got %+v", a.obs())
	}
	post(a.endStream, "", 200)
	if s, c, p := asked(stage), asked(camera), asked(phone); s != 0 || c != 1 || p != 0 {
		t.Errorf("asked %d %d %d pages, want only the allowed one", s, c, p)
	}
	delete(a.subs, camera) // its source was closed
	post(a.endStream, "", 403)
}

func TestObsReportsOnlyFromPC(t *testing.T) {
	a := &app{subs: map[*sub]bool{}}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("POST", "https://192.168.1.2/api/obs", strings.NewReader(`{}`)))
	if w.Code != 403 {
		t.Errorf("a phone could report for OBS: %d", w.Code)
	}
}
