package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Reading pictures for the floating window, including moving GIF, PNG and WebP.

// piece is one step of a moving picture, as stored in the file.
type piece struct {
	img     image.Image
	at      image.Point
	wait    time.Duration
	replace bool // instead of drawing over what is there
	after   int  // what happens to its area afterwards: 0 stays, 1 cleared, 2 put back
}

// picture is ready to show: scaled, and placed inside the puppet's area.
type picture struct {
	frames []*image.RGBA
	ends   []time.Duration // when each frame is over; empty for a still picture
}

func (p *picture) frame(t time.Duration) (int, *image.RGBA) {
	if p == nil || len(p.frames) == 0 {
		return 0, nil
	}
	if n := len(p.ends); n > 0 {
		t %= p.ends[n-1]
		for i, end := range p.ends {
			if t < end {
				return i, p.frames[i]
			}
		}
	}
	return 0, p.frames[0]
}

// readPicture fits a picture into an area of w by h, resting on its bottom edge.
func readPicture(b []byte, w, h int) (*picture, error) {
	size, pieces, err := readPieces(b)
	if err != nil {
		return nil, err
	}
	if size.X < 1 || size.Y < 1 {
		return nil, errors.New("empty picture")
	}
	k := min(float64(w)/float64(size.X), float64(h)/float64(size.Y))
	fw, fh := max(1, int(float64(size.X)*k+.5)), max(1, int(float64(size.Y)*k+.5))
	to := image.Rect(0, 0, fw, fh).Add(image.Pt((w-fw)/2, h-fh))
	p := &picture{}
	add := func(src image.Image) {
		out := image.NewRGBA(to)
		xdraw.CatmullRom.Scale(out, to, src, src.Bounds(), draw.Src, nil)
		p.frames = append(p.frames, out)
	}
	if len(pieces) == 1 && pieces[0].img.Bounds().Size() == size {
		add(pieces[0].img)
		return p, nil
	}
	canvas, end := image.NewRGBA(image.Rectangle{Max: size}), time.Duration(0)
	for _, s := range pieces {
		area := image.Rectangle{Max: s.img.Bounds().Size()}.Add(s.at)
		var before *image.RGBA
		if s.after == 2 {
			before = image.NewRGBA(canvas.Rect)
			copy(before.Pix, canvas.Pix)
		}
		op := draw.Over
		if s.replace {
			op = draw.Src
		}
		draw.Draw(canvas, area, s.img, s.img.Bounds().Min, op)
		add(canvas)
		if s.wait <= 10*time.Millisecond { // browsers do the same
			s.wait = 100 * time.Millisecond
		}
		end += s.wait
		p.ends = append(p.ends, end)
		switch s.after {
		case 1:
			draw.Draw(canvas, area, image.Transparent, image.Point{}, draw.Src)
		case 2:
			canvas = before
		}
	}
	return p, nil
}

func readPieces(b []byte) (image.Point, []piece, error) {
	switch {
	case bytes.HasPrefix(b, []byte("GIF8")):
		g, err := gif.DecodeAll(bytes.NewReader(b))
		if err != nil {
			return image.Point{}, nil, err
		}
		out := []piece{}
		for i, im := range g.Image {
			s := piece{img: im, at: im.Rect.Min, wait: time.Duration(g.Delay[i]) * 10 * time.Millisecond}
			switch g.Disposal[i] {
			case gif.DisposalBackground:
				s.after = 1
			case gif.DisposalPrevious:
				s.after = 2
			}
			out = append(out, s)
		}
		return image.Pt(g.Config.Width, g.Config.Height), out, nil
	case bytes.HasPrefix(b, []byte("\x89PNG")):
		if size, s, err := movingPNG(b); err == nil && len(s) > 0 {
			return size, s, nil
		}
	case len(b) > 12 && string(b[8:12]) == "WEBP":
		if size, s, err := movingWebP(b); err == nil && len(s) > 0 {
			return size, s, nil
		}
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return image.Point{}, nil, err
	}
	return im.Bounds().Size(), []piece{{img: im}}, nil
}

var errCut = errors.New("the picture is cut off")

// movingPNG turns each step of an animated PNG back into a PNG of its own.
// It returns nothing for an ordinary one.
func movingPNG(b []byte) (size image.Point, out []piece, err error) {
	const sig = "\x89PNG\r\n\x1a\n"
	chunk := func(w *bytes.Buffer, kind string, data []byte) {
		binary.Write(w, binary.BigEndian, uint32(len(data)))
		body := append([]byte(kind), data...)
		w.Write(body)
		binary.Write(w, binary.BigEndian, crc32.ChecksumIEEE(body))
	}
	var head, shared, data, control []byte
	moving := false
	flush := func() error {
		if control == nil || len(data) == 0 {
			return nil
		}
		c, u16, u32 := control, binary.BigEndian.Uint16, binary.BigEndian.Uint32
		var w bytes.Buffer
		w.WriteString(sig)
		chunk(&w, "IHDR", append(append([]byte{}, c[4:12]...), head[8:]...))
		w.Write(shared)
		chunk(&w, "IDAT", data)
		chunk(&w, "IEND", nil)
		im, err := png.Decode(&w)
		if err != nil {
			return err
		}
		den := max(1, int(u16(c[22:])))
		if u16(c[22:]) == 0 {
			den = 100
		}
		out = append(out, piece{img: im, at: image.Pt(int(u32(c[12:])), int(u32(c[16:]))),
			wait: time.Duration(u16(c[20:])) * time.Second / time.Duration(den), after: int(c[24]), replace: c[25] == 0})
		data = nil
		return nil
	}
	for p := b[min(len(b), len(sig)):]; len(p) >= 12; {
		n := int(binary.BigEndian.Uint32(p))
		if n < 0 || n > len(p)-12 {
			return size, nil, errCut
		}
		kind, body := string(p[4:8]), p[8:8+n]
		switch kind {
		case "IHDR":
			if n != 13 {
				return size, nil, errCut
			}
			head = body
			size = image.Pt(int(binary.BigEndian.Uint32(body)), int(binary.BigEndian.Uint32(body[4:])))
		case "acTL":
			moving = true
		case "PLTE", "tRNS":
			chunk2 := bytes.Buffer{}
			chunk(&chunk2, kind, body)
			shared = append(shared, chunk2.Bytes()...)
		case "fcTL":
			if n != 26 || head == nil {
				return size, nil, errCut
			}
			if err := flush(); err != nil {
				return size, nil, err
			}
			control = body
		case "IDAT":
			if !moving {
				return size, nil, nil
			}
			if control != nil {
				data = append(data, body...)
			}
		case "fdAT":
			if n < 4 {
				return size, nil, errCut
			}
			data = append(data, body[4:]...)
		}
		p = p[12+n:]
	}
	return size, out, flush()
}

// movingWebP does the same for an animated WebP.
func movingWebP(b []byte) (size image.Point, out []piece, err error) {
	u24 := func(p []byte) int { return int(p[0]) | int(p[1])<<8 | int(p[2])<<16 }
	for p := b[12:]; len(p) >= 8; {
		n := int(binary.LittleEndian.Uint32(p[4:]))
		if n < 0 || n > len(p)-8 {
			return size, nil, errCut
		}
		body := p[8 : 8+n]
		switch string(p[:4]) {
		case "VP8X":
			if n < 10 {
				return size, nil, errCut
			}
			size = image.Pt(u24(body[4:])+1, u24(body[7:])+1)
		case "ANMF":
			if n < 24 {
				return size, nil, errCut
			}
			frame := body[16:]
			var w bytes.Buffer
			w.WriteString("WEBP")
			if string(frame[:4]) == "ALPH" { // needs a header that announces it
				w.WriteString("VP8X\x0a\x00\x00\x00\x10\x00\x00\x00")
				w.Write(body[6:12])
			}
			w.Write(frame)
			file := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(w.Len()))...)
			im, err := webp.Decode(bytes.NewReader(append(file, w.Bytes()...)))
			if err != nil {
				return size, nil, err
			}
			out = append(out, piece{img: im, at: image.Pt(u24(body)*2, u24(body[3:])*2),
				wait: time.Duration(u24(body[12:])) * time.Millisecond, after: int(body[15] & 1), replace: body[15]&2 != 0})
		}
		p = p[min(len(p), 8+n+n&1):]
	}
	return size, out, nil
}
