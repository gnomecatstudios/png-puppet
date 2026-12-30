package main

import (
	"os"
	"testing"
	"time"
)

// Each file shows a red, then a blue, then a green block, stepping to the
// right along the bottom of an otherwise see-through picture.
func TestMovingPictures(t *testing.T) {
	for _, name := range []string{"move.png", "move.gif", "lossless.webp", "lossy.webp"} {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		p, err := readPicture(b, 40, 60)
		if err != nil || len(p.frames) != 3 {
			t.Fatal(name, err, "frames:", len(p.frames))
		}
		for i := 0; i < 6; i++ {
			_, im := p.frame(time.Duration(i)*100*time.Millisecond + 50*time.Millisecond)
			for block := 0; block < 3; block++ {
				c := im.RGBAAt(block*12+6, 50) // the picture rests on the bottom of the area
				v := []uint8{c.R, c.B, c.G}
				if shown := block == i%3; shown != (c.A > 200) || shown && v[block] < 200 {
					t.Errorf("%s step %d block %d: %v", name, i, block, c)
				}
			}
			if a := im.RGBAAt(20, 25).A; a > 20 {
				t.Errorf("%s: the empty part is not see-through (%d)", name, a)
			}
		}
	}
	for _, b := range [][]byte{nil, []byte("RIFF\x00\x00\x00\x00WEBPANMF\xff\xff\x00\x00"), []byte("\x89PNG\r\n\x1a\n\xff\xff\xff\xffIHDR....")} {
		if _, err := readPicture(b, 40, 40); err == nil {
			t.Error("damaged file accepted")
		}
	}
}

func TestPickLayers(t *testing.T) {
	pic := map[string][]string{"idle": {"x"}}
	a := &puppetAvatar{Layers: []puppetLayer{
		{ID: "n", Trigger: "neutral", Slots: pic}, {ID: "h", Trigger: "happy", Slots: pic}, {ID: "e", Trigger: "sad"},
		{ID: "left", Trigger: "any", Head: []string{"left"}, Overlay: true, Slots: pic}, {ID: "hat", Trigger: "manual", Overlay: true, Slots: pic}, {ID: "m", Trigger: "manual", Slots: pic},
	}}
	for _, c := range []struct{ trig, head, pin, want string }{
		{"neutral", "center", "", "n"}, {"happy", "center", "", "h"}, {"sad", "center", "", "n"}, {"happy", "left", "", "h left"},
		{"neutral", "center", "hat", "n hat"}, {"happy", "center", "m", "m"},
	} {
		got := ""
		for _, i := range pickLayers(a, c.trig, c.head, c.pin) {
			if got != "" {
				got += " "
			}
			got += a.Layers[i].ID
		}
		if got != c.want {
			t.Errorf("%v: got %q", c, got)
		}
	}
}

func TestFloatIsSeeThrough(t *testing.T) {
	dir := t.TempDir()
	b, _ := os.ReadFile("testdata/move.gif")
	id := "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff.gif"
	os.Mkdir(dir+"/images", 0o700)
	os.WriteFile(dir+"/images/"+id, b, 0o600)
	p := newFloatPuppet(dir)
	const size = 200
	pix := make([]byte, size*size*4)
	alpha := func(x, y int) byte { return pix[(y*size+x)*4+3] }
	p.setConfig(nil)
	if !p.draw(pix, size, false) || alpha(5, 5) != 255 {
		t.Fatal("an empty window should say why")
	}
	p.setConfig(&puppetConfig{Avatars: []puppetAvatar{{Layers: []puppetLayer{{ID: "l", Trigger: "neutral", Slots: map[string][]string{"idle": {id}}}}}}})
	eventually(t, "the picture shows", func() bool { p.draw(pix, size, false); return alpha(5, 5) == 0 && p.flat != nil })
	for i := 0; i < len(pix); i += 4 {
		if a := pix[i+3]; pix[i] > a || pix[i+1] > a || pix[i+2] > a {
			t.Fatal("colors are not multiplied by alpha")
		}
	}
	if p.draw(pix, size, true); alpha(0, 0) != 255 || alpha(100, 20) != 0 {
		t.Fatal("outline")
	}
}

func TestAtStart(t *testing.T) {
	a := &app{dir: t.TempDir(), config: []byte("null")}
	want := func(can, float, page bool) {
		t.Helper()
		if f, p := a.atStart(can); f != float || p != page {
			t.Errorf("window %v page %v, want %v %v", f, p, float, page)
		}
	}
	want(true, true, true) // nothing to show yet, so help adding a picture
	a.config = []byte(`{"avatars":[{"id":"a","layers":[{"slots":{"idle":["x"]}}]}],"active":"a"}`)
	want(true, true, false)
	want(false, false, true)
	writeFile(a.floatOff(), nil) // closed on purpose
	want(true, false, true)
}
