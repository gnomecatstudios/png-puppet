package main

import "testing"

func cams(a *app, list ...source) {
	a.sources = nil
	for _, s := range list {
		s.Kind = "cam"
		a.sources = append(a.sources, s)
	}
	a.pickLive()
}

func TestPickLive(t *testing.T) {
	a := &app{}
	desk, side, me := source{ID: "a", Slot: 1}, source{ID: "b", Slot: 2}, source{ID: "c", Slot: 3, Face: true}
	check := func(what string, want int) {
		t.Helper()
		if a.live != want {
			t.Errorf("%s: camera %d is live, want %d", what, a.live, want)
		}
	}
	cams(a, me)
	check("a face is never picked by itself", 0)
	cams(a, me, desk)
	check("first desk camera", 1)
	cams(a, me, desk, side)
	check("a new camera doesn't take over", 1)
	cams(a, me, side)
	check("another desk camera stands in", 2)
	cams(a, me, side, desk)
	check("the chosen one returns", 1)
	cams(a, me)
	check("only the face is left", 0)
	a.want = 3
	cams(a, me, desk)
	check("a face can be chosen", 3)
	cams(a, desk)
	check("chosen face gone", 1)
}

func TestSlots(t *testing.T) {
	a := &app{slots: map[string]int{}}
	for _, c := range []struct {
		dev       string
		ask, want int
	}{{"a", 0, 1}, {"b", 1, 2}, {"a", 5, 1}, {"c", 7, 7}, {"d", 0, 3}, {"e", -4, 4}} {
		if n := a.slotFor(c.dev, c.ask); n != c.want {
			t.Errorf("%s asking for %d got %d, want %d", c.dev, c.ask, n, c.want)
		}
	}
}

func TestCameraShape(t *testing.T) {
	for in, want := range map[string]string{"landscape": "landscape", "portrait": "portrait", "": "", "round": ""} {
		if got := cameraShape(in); got != want {
			t.Errorf("%q gave %q, want %q", in, got, want)
		}
	}
}
