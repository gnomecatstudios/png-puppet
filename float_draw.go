package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// The floating window's own drawing of the PNGtuber. It follows web/puppet.js,
// so a change to how the puppet behaves belongs in both.

type puppetLayer struct {
	ID      string              `json:"id"`
	Trigger string              `json:"trigger"`
	Head    []string            `json:"head"`
	Overlay bool                `json:"overlay"`
	Slots   map[string][]string `json:"slots"`
}

type puppetAvatar struct {
	ID      string        `json:"id"`
	FPS     float64       `json:"fps"`
	Bounce  bool          `json:"bounce"`
	Follow  bool          `json:"follow"`
	Breathe bool          `json:"breathe"`
	Layers  []puppetLayer `json:"layers"`
}

type puppetConfig struct {
	Avatars []puppetAvatar `json:"avatars"`
	Active  string         `json:"active"`
}

func (c *puppetConfig) avatar() *puppetAvatar {
	if c == nil || len(c.Avatars) == 0 {
		return nil
	}
	for i := range c.Avatars {
		if c.Avatars[i].ID == c.Active {
			return &c.Avatars[i]
		}
	}
	return &c.Avatars[0]
}

var slotNames = []string{"idle", "talk", "blink", "blinktalk"}

func (l *puppetLayer) hasPictures() bool {
	return slices.ContainsFunc(slotNames, func(s string) bool { return len(l.Slots[s]) > 0 })
}

// Missing pictures fall back to the closest one that exists.
var fallback = map[string][]string{
	"idle": {"idle", "blink", "talk", "blinktalk"}, "talk": {"talk", "idle", "blinktalk", "blink"},
	"blink": {"blink", "idle", "talk", "blinktalk"}, "blinktalk": {"blinktalk", "talk", "blink", "idle"},
}

// pickLayers gives the one best match, plus every matching "on top" layer.
func pickLayers(a *puppetAvatar, trig, head, pin string) (out []int) {
	score := func(l *puppetLayer) float64 {
		s := -10.0
		switch l.Trigger {
		case trig:
			s = 4
		case "any":
			s = 1
		case "neutral":
			s = .5
		case "manual":
			s = -20
		}
		if len(l.Head) == 0 {
			return s + 1
		} else if slices.Contains(l.Head, head) {
			return s + 2
		}
		return s - 3
	}
	main, best := -1, 0.0
	for i := range a.Layers {
		l := &a.Layers[i]
		if l.Overlay || !l.hasPictures() {
			continue
		}
		s := score(l)
		if pin != "" && l.ID == pin {
			s = math.Inf(1)
		}
		if main < 0 || s > best {
			main, best = i, s
		}
	}
	for i := range a.Layers {
		l := &a.Layers[i]
		fits := l.Overlay && l.hasPictures() && (pin != "" && l.ID == pin ||
			(l.Trigger == "any" || l.Trigger == trig) && (len(l.Head) == 0 || slices.Contains(l.Head, head)))
		if i == main || fits {
			out = append(out, i)
		}
	}
	return out
}

// eyeSplit finds the line between the two eyes by comparing the open and
// closed pictures: 0..1 across the picture, or false when only one eye changes.
func eyeSplit(open, closed *image.RGBA) (float64, bool) {
	const W = 200
	H := max(1, (W*open.Rect.Dy()+open.Rect.Dx()/2)/open.Rect.Dx())
	small := func(im *image.RGBA) []uint8 {
		o := image.NewNRGBA(image.Rect(0, 0, W, H))
		xdraw.BiLinear.Scale(o, o.Rect, im, im.Rect, draw.Src, nil)
		return o.Pix
	}
	a, b := small(open), small(closed)
	var col [W]float64
	n, sum := 0.0, 0.0
	for i := 0; i < len(a); i += 4 {
		d := 0
		for c := 0; c < 4; c++ {
			d += max(int(a[i+c])-int(b[i+c]), int(b[i+c])-int(a[i+c]))
		}
		if d > 90 {
			x := i / 4 % W
			col[x]++
			n++
			sum += float64(x)
		}
	}
	best, L, R, w, s := 0.0, 0.0, 0.0, 0.0, 0.0
	for x := range col { // split into two clusters
		w += col[x]
		s += col[x] * float64(x)
		if w == 0 || w == n {
			continue
		}
		l, r := s/w, (sum-s)/(n-w)
		if v := w * (n - w) * (r - l) * (r - l); v > best {
			best, L, R = v, l, r
		}
	}
	if best == 0 {
		return 0, false
	}
	from, to := int(math.Round(L)), int(math.Round(R))
	low := slices.Min(col[from : to+1])
	if low > .3*min(slices.Max(col[:from+1]), slices.Max(col[to:])) {
		return 0, false
	}
	at := []int{}
	for x := from; x <= to; x++ {
		if col[x] == low {
			at = append(at, x)
		}
	}
	return (float64(at[len(at)/2]) + .5) / W, true
}

// pictureSet holds every picture of the current PNGtuber, scaled for windows
// up to a certain size.
type pictureSet struct {
	size int
	pics map[string]*picture
}

// The puppet's area inside the window: a margin above and beside it.
func bodyOf(size int) (w, h int) { return max(1, size*82/100), max(1, size*92/100) }

type item struct {
	im       *image.RGBA
	z        int
	from, to int // the part of the width to show
}

type floatPuppet struct {
	dir  string
	wake chan struct{}

	mu     sync.Mutex // guards what other goroutines set
	loaded bool       // the settings have arrived
	config *puppetConfig
	face   face
	pin    string
	want   int // picture size to have ready
	set    *pictureSet

	// Only used while drawing.
	start      time.Time
	last       time.Duration
	talkUntil  time.Duration
	nextBlink  time.Duration
	x, y, roll float64
	hop        float64
	clock      map[string]slotClock
	splits     map[string]float64 // -1: only one eye
	flat       *image.RGBA        // the current pictures laid over each other
	flatKey    string
	flatSize   int
	drawn      string
}

type slotClock struct {
	slot string
	at   time.Duration
}

func newFloatPuppet(dir string) *floatPuppet {
	p := &floatPuppet{dir: dir, wake: make(chan struct{}, 1), start: time.Now(), nextBlink: 3 * time.Second,
		clock: map[string]slotClock{}, splits: map[string]float64{}}
	go p.loadPictures()
	return p
}

func (p *floatPuppet) nudge() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *floatPuppet) setConfig(c *puppetConfig) {
	p.mu.Lock()
	p.config, p.loaded = c, true
	p.mu.Unlock()
	p.nudge()
}

// loadPictures keeps the pictures ready in the background. The old ones stay
// on screen until the new ones are there.
func (p *floatPuppet) loadPictures() {
	for range p.wake {
		p.mu.Lock()
		a, size, old := p.config.avatar(), p.want, p.set
		p.mu.Unlock()
		if a == nil || size == 0 {
			continue
		}
		ids, seen := []string{}, map[string]bool{}
		for _, s := range slotNames {
			for _, l := range a.Layers {
				for _, id := range l.Slots[s] {
					if !seen[id] && imageID.MatchString(id) {
						seen[id] = true
						ids = append(ids, id)
					}
				}
			}
		}
		next := &pictureSet{size: size, pics: map[string]*picture{}}
		if old != nil && old.size == size {
			for id, pic := range old.pics {
				if seen[id] {
					next.pics[id] = pic
				}
			}
			ids = slices.DeleteFunc(ids, func(id string) bool { return next.pics[id] != nil })
		}
		w, h := bodyOf(size)
		var wg sync.WaitGroup
		var mu sync.Mutex
		slots := make(chan struct{}, min(4, runtime.NumCPU()))
		for _, id := range ids {
			wg.Add(1)
			slots <- struct{}{}
			go func(id string) {
				defer func() { <-slots; wg.Done() }()
				pic := &picture{} // a damaged file shows as nothing
				if b, err := os.ReadFile(filepath.Join(p.dir, "images", id)); err == nil {
					if q, err := readPicture(b, w, h); err == nil {
						pic = q
					}
				}
				mu.Lock()
				next.pics[id] = pic
				mu.Unlock()
			}(id)
		}
		wg.Wait()
		p.mu.Lock()
		p.set = next
		p.mu.Unlock()
	}
}

// winkItems shows half of the open and half of the closed picture.
func (p *floatPuppet) winkItems(l *puppetLayer, set *pictureSet, talk bool, side string, z int) (out []item, key string) {
	s := l.Slots
	a, b := "idle", "blink"
	if talk && len(s["talk"]) > 0 && len(s["blinktalk"]) > 0 {
		a, b = "talk", "blinktalk"
	} else if len(s[a]) == 0 || len(s[b]) == 0 {
		return nil, ""
	}
	ia, ib := s[a][0], s[b][0]
	_, open := set.pics[ia].frame(0)
	_, closed := set.pics[ib].frame(0)
	if ia == ib || open == nil || closed == nil {
		return nil, ""
	}
	split, ok := p.splits[ia+ib]
	if !ok {
		if split, ok = eyeSplit(open, closed); !ok {
			split = -1
		}
		p.splits[ia+ib] = split
	}
	w, _ := bodyOf(set.size)
	if split < 0 {
		return []item{{closed, z, 0, w}}, ib
	}
	lid := item{closed, z + 1, 0, w}
	x := closed.Rect.Min.X + int(split*float64(closed.Rect.Dx())+.5)
	if side == "left" {
		lid.to = x
	} else {
		lid.from = x
	}
	return []item{{open, z, 0, w}, lid}, ia + ib + side
}

// draw paints the window as it should look now into pix, which is size by size
// pixels of blue, green, red and alpha, with the colors already multiplied by
// alpha as Windows wants them. It returns false when nothing has changed.
func (p *floatPuppet) draw(pix []byte, size int, outline bool) bool {
	now := time.Since(p.start)
	steps := min(10, (now-p.last).Seconds()*60) // the movements are tuned for 60 pictures a second
	p.last = now
	want := 256
	for want < size {
		want = want * 3 / 2
	}
	p.mu.Lock()
	a, f, pin, set, loaded := p.config.avatar(), p.face, p.pin, p.set, p.loaded
	changed := p.want != want
	p.want = want
	p.mu.Unlock()
	if changed {
		p.nudge()
	}

	empty := a == nil || !slices.ContainsFunc(a.Layers, func(l puppetLayer) bool { return l.hasPictures() })
	if empty || set == nil {
		p.flat, p.flatKey = nil, ""
		key := fmt.Sprint(size, outline, loaded && empty)
		if key == p.drawn {
			return false
		}
		p.drawn = key
		clear(pix)
		if loaded && empty {
			drawNote(pix, size, "Your PNGtuber appears here once you add a picture on the PNG Puppet page.")
		}
		if outline {
			drawOutline(pix, size)
		}
		return true
	}

	if f.On && f.Talk {
		p.talkUntil = now + 90*time.Millisecond // stops one-frame flicker
	}
	talk, blink := now < p.talkUntil, f.On && f.Blink
	if !f.On { // nobody tracked: blink now and then so it still looks alive
		if now > p.nextBlink+140*time.Millisecond {
			p.nextBlink = now + time.Duration(2500+rand.Intn(3500))*time.Millisecond
		}
		blink = now > p.nextBlink
	}
	trig, head := "neutral", "center"
	if f.On && f.Trig != "" {
		trig = f.Trig
	}
	if f.On && f.Head != "" {
		head = f.Head
	}
	state := map[[2]bool]string{{false, false}: "idle", {true, false}: "talk", {false, true}: "blink", {true, true}: "blinktalk"}[[2]bool{talk, blink}]
	bw, bh := bodyOf(set.size)
	items, key, ready := []item{}, strings.Builder{}, true
	for _, i := range pickLayers(a, trig, head, pin) {
		l := &a.Layers[i]
		if f.On && f.Wink != "" && !blink && !strings.HasPrefix(l.Trigger, "wink") {
			if its, k := p.winkItems(l, set, talk, f.Wink, i*2); its != nil {
				items = append(items, its...)
				fmt.Fprint(&key, i, k, ";")
				continue
			}
		}
		for _, slot := range fallback[state] {
			ids := l.Slots[slot]
			if len(ids) == 0 {
				continue
			}
			c, ok := p.clock[l.ID]
			if !ok || c.slot != slot {
				c = slotClock{slot, now}
				p.clock[l.ID] = c
			}
			fps := a.FPS
			if fps <= 0 {
				fps = 6
			}
			id := ids[int((now-c.at).Seconds()*fps)%len(ids)]
			pic := set.pics[id]
			ready = ready && pic != nil
			if n, im := pic.frame(now); im != nil {
				items = append(items, item{im, i * 2, 0, bw})
				fmt.Fprint(&key, i, id, n, ";")
			}
			break
		}
	}
	if k := fmt.Sprint(set.size, key.String()); ready && k != p.flatKey { // keep the old picture until the new one is ready
		sort.SliceStable(items, func(i, j int) bool { return items[i].z < items[j].z })
		p.flat = image.NewRGBA(image.Rect(0, 0, bw, bh))
		for _, it := range items {
			r := it.im.Rect.Intersect(image.Rect(it.from, 0, it.to, bh))
			draw.Draw(p.flat, r, it.im, r.Min, draw.Over)
		}
		p.flatKey, p.flatSize = k, set.size
	}
	if p.flat == nil {
		return false
	}

	ease := func(v *float64, to, s float64) { *v += (to - *v) * (1 - math.Pow(1-s, steps)) }
	tx, ty, tr, th := 0.0, 0.0, 0.0, 0.0
	ms := float64(now) / float64(time.Millisecond)
	if a.Follow && f.On {
		tx, ty, tr = f.X*14, f.Y*10, f.Roll*.7
	}
	if a.Bounce && talk {
		th = 2.2 + math.Sin(ms/55)*1.4
	}
	ease(&p.x, tx, .18)
	ease(&p.y, ty, .18)
	ease(&p.roll, tr, .18)
	ease(&p.hop, th, .3)
	br := 0.0
	if a.Breathe {
		br = math.Sin(ms/900) * .006
	}

	// Skip the work while it moves less than a tenth of a pixel.
	tenth := float64(size) / 10
	k := fmt.Sprintf("%d %t %s %.0f %.0f %.0f %.0f", size, outline, p.flatKey, p.x*tenth, (p.y-p.hop)*tenth, p.roll*tenth/6, br*tenth*100)
	if k == p.drawn {
		return false
	}
	p.drawn = k
	clear(pix)
	w, h := float64(size)*.82, float64(size)*.92
	drawTurned(pix, size, p.flat, turn{
		cx: float64(size) / 2, cy: float64(size), // it turns around the middle of its bottom edge
		dx: p.x / 100 * w, dy: (p.y - p.hop) / 100 * h,
		angle: p.roll * math.Pi / 180,
		sx:    (1 - br/2) * float64(size) / float64(p.flatSize), sy: (1 + br) * float64(size) / float64(p.flatSize),
	})
	if outline {
		drawOutline(pix, size)
	}
	return true
}

type turn struct{ cx, cy, dx, dy, angle, sx, sy float64 }

// drawTurned draws src, whose bottom middle goes to (cx+dx, cy+dy), turned and
// scaled. Pixels in between are blended, so edges stay smooth.
func drawTurned(pix []byte, size int, src *image.RGBA, t turn) {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	sin, cos := math.Sincos(t.angle)
	ox, oy := t.cx+t.dx, t.cy+t.dy
	const one = 1 << 16
	stepX, stepY := int64(cos/t.sx*one), int64(-sin/t.sy*one)
	rows := func(from, to int) {
		for y := from; y < to; y++ {
			px, py := .5-ox, float64(y)+.5-oy
			u := int64(((px*cos+py*sin)/t.sx + float64(sw)/2 - .5) * one)
			v := int64(((-px*sin+py*cos)/t.sy + float64(sh) - .5) * one)
			out := pix[y*size*4 : (y+1)*size*4]
			for x := 0; x < size; x, u, v = x+1, u+stepX, v+stepY {
				ix, iy := int(u>>16), int(v>>16)
				if ix < -1 || iy < -1 || ix >= sw || iy >= sh {
					continue
				}
				fx, fy := uint32(u>>8)&255, uint32(v>>8)&255
				var r, g, b, al uint32
				add := func(x, y int, k uint32) {
					if k == 0 || x < 0 || y < 0 || x >= sw || y >= sh {
						return
					}
					s := src.Pix[y*src.Stride+x*4:][:4:4]
					r += uint32(s[0]) * k
					g += uint32(s[1]) * k
					b += uint32(s[2]) * k
					al += uint32(s[3]) * k
				}
				add(ix, iy, (256-fx)*(256-fy))
				add(ix+1, iy, fx*(256-fy))
				add(ix, iy+1, (256-fx)*fy)
				add(ix+1, iy+1, fx*fy)
				const half = 1 << 15
				o := out[x*4:][:4:4]
				o[0], o[1], o[2], o[3] = uint8((b+half)>>16), uint8((g+half)>>16), uint8((r+half)>>16), uint8((al+half)>>16)
			}
		}
	}
	parts := min(4, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := 0; i < parts; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); rows(size*i/parts, size*(i+1)/parts) }(i)
	}
	wg.Wait()
}

// drawOutline marks the window's edge with dashes.
func drawOutline(pix []byte, size int) {
	thick := max(2, size/200)
	dash := thick * 4
	set := func(x, y int) { copy(pix[(y*size+x)*4:], []byte{0x5c, 0xb3, 0xff, 0xff}) }
	for i := 0; i < size; i++ {
		if i/dash%2 == 1 {
			continue
		}
		for t := 0; t < thick; t++ {
			set(i, t)
			set(i, size-1-t)
			set(t, i)
			set(size-1-t, i)
		}
	}
}

// drawNote fills the window with a message.
func drawNote(pix []byte, size int, text string) {
	im := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(im, im.Rect, image.NewUniform(color.RGBA{0x1c, 0x19, 0x24, 0xff}), image.Point{}, draw.Src)
	if ft, err := opentype.Parse(gomedium.TTF); err == nil {
		px := max(9, float64(size)/22)
		if fc, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull}); err == nil {
			d := font.Drawer{Dst: im, Src: image.NewUniform(color.RGBA{0xf0, 0xed, 0xf6, 0xff}), Face: fc}
			lines := []string{""}
			for _, word := range strings.Fields(text) {
				last := &lines[len(lines)-1]
				if try := strings.TrimSpace(*last + " " + word); *last == "" || d.MeasureString(try).Ceil() < size*8/10 {
					*last = try
				} else {
					lines = append(lines, word)
				}
			}
			for i, line := range lines {
				y := float64(size)/2 + px*1.4*(float64(i)-float64(len(lines))/2+.75)
				d.Dot = fixed.P((size-d.MeasureString(line).Ceil())/2, int(y))
				d.DrawString(line)
			}
		}
	}
	for i := 0; i < len(im.Pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = im.Pix[i+2], im.Pix[i+1], im.Pix[i], im.Pix[i+3]
	}
}
