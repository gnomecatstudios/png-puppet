// PNG Puppet: hosts a PNGtuber on this PC and takes expressions from a phone.
//
//	http://localhost:8787   control page + OBS stage, reachable from this PC only
//	https://<lan-ip>:8443   phone page, needs the pairing key inside the QR code
//	                        (over Wi-Fi, or a USB cable: see usb.go)
//
// HTTPS is needed because phones only allow camera access on secure pages.
package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/big"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

const (
	localPort  = "8787"
	phonePort  = "8443"
	maxImage   = 40 << 20
	maxConfig  = 4 << 20
	cookieName = "pngpuppet"
)

type face struct {
	On    bool    `json:"on"`
	Talk  bool    `json:"talk"`
	Blink bool    `json:"blink"`
	Wink  string  `json:"wink"`
	Trig  string  `json:"trig"`
	Head  string  `json:"head"`
	Roll  float64 `json:"roll"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

type app struct {
	dir string
	key string

	mu       sync.Mutex
	version  int
	config   json.RawMessage
	pin      string
	lastFace time.Time
	phoneOn  bool
	subs     map[*sub]bool
	sources  []source
	rev      int
	slots    map[string]int // camera number each phone keeps while this runs
	live     int            // camera number /camera shows, 0 for none
	want     int            // the one last chosen, shown again when it comes back

	lastObs obsState // as last sent to the pages

	endPass string // the saved password for ending the stream, hashed
	locked  bool   // whether there is one

	passing sync.Mutex // held while a password is checked or set, before mu
	wrong   int
	wrongAt time.Time

	updating sync.Mutex

	floating sync.Mutex
	float    floatState
	floatIn  io.WriteCloser // nil while the floating window is closed
}

func main() {
	log.SetFlags(0)
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(buildMark)
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--float" {
		runFloat(os.Args[2], os.Args[3] == "true")
		return
	}
	if err := run(); err != nil {
		fmt.Println("\nPNG Puppet could not start:", err)
		fmt.Println("Press Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(1)
	}
}

func run() error {
	home := "http://localhost:" + localPort
	updated := len(os.Args) > 1 && os.Args[1] == "--updated"
	if updated {
		useWindow()
	} else if alreadyRunning(home) {
		fmt.Println("PNG Puppet is already running. Opening its page.")
		openBrowser(home)
		return nil
	}

	dir := os.Getenv("PNGPUPPET_DATA")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "PNGPuppet")
	}
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o700); err != nil {
		return err
	}

	a := &app{dir: dir, version: 1, subs: map[*sub]bool{}, sources: []source{}, slots: map[string]int{}}
	a.float.Through = readPlace(dir).Through
	if err := a.load(); err != nil {
		return err
	}
	wifi, _ := lanIPs()
	cert, err := loadCert(filepath.Join(dir, "certificate.pem"), wifi)
	if err != nil {
		return err
	}

	local, err := listen("127.0.0.1:"+localPort, updated)
	if err != nil {
		return fmt.Errorf("port %s is in use by another program (%w)", localPort, err)
	}
	lan, err := listen(":"+phonePort, updated)
	if err != nil {
		return fmt.Errorf("port %s is in use by another program (%w)", phonePort, err)
	}

	quiet := log.New(io.Discard, "", 0)
	mux := a.routes()
	errs := make(chan error, 2)
	go func() {
		s := &http.Server{Handler: localOnly(secure(mux)), ErrorLog: quiet, ReadHeaderTimeout: 10 * time.Second}
		errs <- s.Serve(local)
	}()
	go func() {
		s := &http.Server{
			Handler: a.paired(secure(mux)), ErrorLog: quiet, ReadHeaderTimeout: 10 * time.Second,
			TLSConfig: &tls.Config{GetCertificate: (&certs{dir: dir, main: cert}).get, MinVersion: tls.VersionTLS12},
		}
		errs <- s.ServeTLS(lan, "", "")
	}()
	go a.watchPhone()
	go a.watchNetwork()

	go removeOld()

	fmt.Println("PNG Puppet " + appVersion + " is running.")
	fmt.Println()
	fmt.Println("  Settings:           ", home)
	fmt.Println("  OBS browser source: ", home+"/stage")
	fmt.Println("  OBS stream overlay: ", home+"/overlay")
	fmt.Println("  OBS phone camera:   ", home+"/camera")
	fmt.Println("  Camera switcher:    ", home+"/cameras")
	fmt.Println("  OBS phone mic:      ", home+"/mic")
	fmt.Println("  Your pictures:      ", dir)
	fmt.Println()
	fmt.Println("Leave this window open while you stream. Close it to stop.")
	float, page := a.atStart(canFloat)
	if float {
		fmt.Println("Your PNGtuber is on your desktop. Right-click it for settings, or start PNG Puppet again.")
		go func() {
			a.floating.Lock()
			defer a.floating.Unlock()
			a.mu.Lock()
			open, through := a.floatIn != nil, a.float.Through
			a.mu.Unlock()
			if open {
				return
			}
			if err := a.openFloat(through); err != nil {
				fmt.Println(err)
				if !page && !updated {
					openBrowser(home)
				}
			}
		}()
	}
	if page && !updated { // after an update the page that asked for it reloads itself
		openBrowser(home)
	}
	return <-errs
}

// listen opens a port. After an update the old copy needs a moment to close.
func listen(addr string, wait bool) (net.Listener, error) {
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		l, err := net.Listen("tcp", addr)
		if err == nil || !wait || time.Now().After(end) {
			return l, err
		}
	}
}

/* ---------- storage ---------- */

type saved struct {
	Version int             `json:"version"`
	Config  json.RawMessage `json:"config"`
}

func writeFile(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (a *app) load() error {
	keyFile := filepath.Join(a.dir, "pairing-key.txt")
	if b, err := os.ReadFile(keyFile); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		a.key = strings.TrimSpace(string(b))
	} else {
		k := make([]byte, 16)
		if _, err := rand.Read(k); err != nil {
			return err
		}
		a.key = hex.EncodeToString(k)
		if err := writeFile(keyFile, []byte(a.key)); err != nil {
			return err
		}
	}
	if err := a.loadPassword(); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(a.dir, "puppet.json"))
	if errors.Is(err, fs.ErrNotExist) {
		a.config = json.RawMessage("null")
		return nil
	}
	if err != nil {
		return err
	}
	var s saved
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("puppet.json is damaged (%w)", err)
	}
	a.version, a.config = s.Version, s.Config
	a.sweep()
	return nil
}

// sweep removes pictures no avatar uses. It only runs at startup, so undo
// works for the whole session.
func (a *app) sweep() {
	files, _ := os.ReadDir(filepath.Join(a.dir, "images"))
	text := string(a.config)
	for _, f := range files {
		if !strings.Contains(text, f.Name()) {
			os.Remove(filepath.Join(a.dir, "images", f.Name()))
		}
	}
}

/* ---------- live updates ---------- */

func (a *app) send(v any) { // a.mu held
	b, _ := json.Marshal(v)
	m, _ := v.(map[string]any)
	isFace := m["type"] == "face"
	for s := range a.subs {
		// Faces come 30 times a second, so they never fill the space other messages need.
		if isFace && (s.role != "" || len(s.ch) > 16) {
			continue
		}
		select {
		case s.ch <- b:
		default: // slow page: skip this one, another follows
		}
	}
}

func (a *app) watchPhone() {
	for range time.Tick(500 * time.Millisecond) {
		a.mu.Lock()
		if a.phoneOn && time.Since(a.lastFace) > 2500*time.Millisecond {
			a.phoneOn = false
			a.send(map[string]any{"type": "phone", "on": false})
		}
		a.mu.Unlock()
	}
}

/* ---------- web ---------- */

var imageID = regexp.MustCompile(`^[0-9a-f]{64}\.(png|gif|webp|jpg)$`)

func (a *app) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/hello", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]string{"app": "pngpuppet", "version": appVersion})
	})
	m.HandleFunc("GET /api/info", a.info)
	m.HandleFunc("POST /api/pair", a.pair)
	m.HandleFunc("GET /api/state", a.getState)
	m.HandleFunc("PUT /api/state", a.putState)
	m.HandleFunc("POST /api/image", a.putImage)
	m.HandleFunc("GET /img/{id}", a.getImage)
	m.HandleFunc("POST /api/pin", a.setPin)
	m.HandleFunc("POST /api/face", a.setFace)
	m.HandleFunc("GET /api/events", a.events)
	m.HandleFunc("POST /api/media", a.setMedia)
	m.HandleFunc("POST /api/signal", a.signal)
	m.HandleFunc("POST /api/camera", a.setCamera)
	m.HandleFunc("POST /api/live", a.setLive)
	m.HandleFunc("POST /api/obs", pcOnly(a.setObs))
	m.HandleFunc("POST /api/obs/end", a.endStream)
	m.HandleFunc("POST /api/obs/password", pcOnly(a.setPassword))
	m.HandleFunc("GET /api/update", pcOnly(a.checkUpdate))
	m.HandleFunc("POST /api/update", pcOnly(a.installLatest))
	m.HandleFunc("POST /api/update/file", pcOnly(a.installFile))
	m.HandleFunc("POST /api/float", pcOnly(a.setFloat))
	m.HandleFunc("GET /", static)
	return m
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

func (a *app) info(w http.ResponseWriter, r *http.Request) {
	if r.TLS != nil {
		fail(w, 403, "only on the PC")
		return
	}
	lan, usb := lanIPs()
	reply(w, 200, map[string]any{
		"ips": lan, "usb": usb, "port": phonePort, "key": a.key,
		"home": "http://localhost:" + localPort, "version": appVersion,
		"canFloat": canFloat,
	})
}

func (a *app) keyOK(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(a.key)) == 1
}

func (a *app) pair(w http.ResponseWriter, r *http.Request) {
	var in struct{ Key string }
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || !a.keyOK(in.Key) {
		fail(w, 401, "wrong key")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: a.key, Path: "/", HttpOnly: true, Secure: r.TLS != nil,
		SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 3600,
	})
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *app) getState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	reply(w, 200, map[string]any{"version": a.version, "config": a.config, "pin": a.pin, "phone": a.phoneOn})
}

func (a *app) putState(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base   int             `json:"base"`
		Config json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConfig)).Decode(&in); err != nil || len(in.Config) == 0 {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if in.Base != a.version {
		fail(w, 409, "changed somewhere else")
		return
	}
	b, _ := json.Marshal(saved{a.version + 1, in.Config})
	if err := writeFile(filepath.Join(a.dir, "puppet.json"), b); err != nil {
		fail(w, 500, "could not save: "+err.Error())
		return
	}
	a.version++
	a.config = in.Config
	a.send(map[string]any{"type": "state", "version": a.version})
	reply(w, 200, map[string]int{"version": a.version})
}

func (a *app) putImage(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImage))
	if err != nil {
		fail(w, 413, "That picture is over 40 MB.")
		return
	}
	ext := map[string]string{"image/png": "png", "image/gif": "gif", "image/webp": "webp", "image/jpeg": "jpg"}[http.DetectContentType(b)]
	if ext == "" {
		fail(w, 415, "That file isn't a PNG, GIF, WebP or JPEG.")
		return
	}
	sum := sha256.Sum256(b)
	id := hex.EncodeToString(sum[:]) + "." + ext
	p := filepath.Join(a.dir, "images", id)
	if _, err := os.Stat(p); err != nil {
		if err := writeFile(p, b); err != nil {
			fail(w, 500, "could not save: "+err.Error())
			return
		}
	}
	reply(w, 200, map[string]string{"id": id})
}

func (a *app) getImage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !imageID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(a.dir, "images", id))
}

func (a *app) setPin(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID string }
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || len(in.ID) > 64 {
		fail(w, 400, "bad data")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pin = in.ID
	a.send(map[string]any{"type": "pin", "id": a.pin})
	reply(w, 200, map[string]string{"pin": a.pin})
}

func clamp(v, lim float64) float64 { return max(-lim, min(lim, v)) }

func (a *app) setFace(w http.ResponseWriter, r *http.Request) {
	var f face
	if json.NewDecoder(io.LimitReader(r.Body, 2048)).Decode(&f) != nil || len(f.Trig) > 32 || len(f.Head) > 32 || len(f.Wink) > 8 {
		fail(w, 400, "bad data")
		return
	}
	f.Roll, f.X, f.Y = clamp(f.Roll, 60), clamp(f.X, 1), clamp(f.Y, 1)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastFace = time.Now()
	if !a.phoneOn {
		a.phoneOn = true
		a.send(map[string]any{"type": "phone", "on": true})
	}
	a.send(map[string]any{"type": "face", "face": f})
	reply(w, 200, map[string]any{"version": a.version, "pin": a.pin})
}

func (a *app) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "no streaming")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	c := &sub{ch: make(chan []byte, 64), role: q.Get("role")}
	if id := q.Get("id"); pageID.MatchString(id) {
		c.id = id
	}
	a.mu.Lock()
	if old := a.subByID(c.id); old != nil {
		old.id = "" // the same page reconnected
	}
	a.subs[c] = true
	first, _ := json.Marshal(map[string]any{"type": "hello", "version": a.version, "pin": a.pin, "phone": a.phoneOn, "sources": a.sources, "live": a.live, "float": a.float, "obs": a.obs(), "locked": a.locked})
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.subs, c)
		a.sendObs()
		if c.id != "" && a.dropSource(c.id, "") {
			a.sendSources()
		}
	}()
	fmt.Fprintf(w, "retry: 1000\ndata: %s\n\n", first)
	fl.Flush()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c.ch:
			fmt.Fprintf(w, "data: %s\n\n", b)
		case <-beat.C:
			io.WriteString(w, ": ok\n\n")
		}
		fl.Flush()
	}
}

func static(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	switch p {
	case "":
		p = "index.html"
	case "phone", "stage", "camera", "cameras", "mic", "float", "overlay":
		p += ".html"
	}
	ct := mime.TypeByExtension(path.Ext(p))
	switch path.Ext(p) { // Windows can have wrong types in its registry
	case ".js", ".mjs":
		ct = "text/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".wasm":
		ct = "application/wasm"
	case ".task":
		ct = "application/octet-stream"
	}
	b, err := webFS.ReadFile("web/" + p)
	if err != nil {
		if b, err = webFS.ReadFile("web/" + p + ".gz"); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasPrefix(p, "lib/") {
		w.Header().Set("Cache-Control", "private, max-age=604800")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Write(b)
}

/* ---------- who may connect ---------- */

// secure keeps pages from contacting anything but this app. It also blocks the
// usage metrics that the face-tracking library would otherwise send out.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' blob:; worker-src 'self' blob:; connect-src 'self' blob: data:; img-src 'self' blob: data:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if r.Method != "GET" && r.Method != "HEAD" {
			scheme := "http://"
			if r.TLS != nil {
				scheme = "https://"
			}
			if o := r.Header.Get("Origin"); o != "" && o != scheme+r.Host {
				fail(w, 403, "wrong origin")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "localhost:"+localPort && r.Host != "127.0.0.1:"+localPort {
			fail(w, 403, "wrong host")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *app) paired(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		needs := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/img/")
		if needs && r.URL.Path != "/api/pair" {
			c, err := r.Cookie(cookieName)
			if err != nil || !a.keyOK(c.Value) {
				fail(w, 401, "scan the QR code first")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

/* ---------- network + certificate ---------- */

// lanIPs lists this PC's private addresses, the one used for real traffic
// first (VirtualBox and VPN adapters add extras that a phone can't reach).
// Those of phones on a USB cable come separately.
func lanIPs() (lan, usb []string) {
	best := ""
	if c, err := net.Dial("udp4", "8.8.8.8:80"); err == nil { // sends nothing
		best = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	lan, usb = []string{}, []string{}
	cabled := usbAdapters()
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				if cabled[i.Index] {
					usb = append(usb, n.IP.String())
				} else {
					lan = append(lan, n.IP.String())
				}
			}
		}
	}
	sort.SliceStable(lan, func(i, j int) bool { return lan[i] == best && lan[j] != best })
	return lan, usb
}

func covers(c *tls.Certificate, ip string) bool {
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	return err == nil && leaf.VerifyHostname(ip) == nil
}

// loadCert reads the certificate in file p, or makes a new one if it doesn't
// cover all the wanted addresses.
func loadCert(p string, want []string) (tls.Certificate, error) {
	seen := map[string]bool{"127.0.0.1": true}
	for _, ip := range want {
		seen[ip] = true
	}
	if b, err := os.ReadFile(p); err == nil {
		if c, err := tls.X509KeyPair(b, b); err == nil {
			if leaf, err := x509.ParseCertificate(c.Certificate[0]); err == nil {
				ok := time.Until(leaf.NotAfter) > 7*24*time.Hour
				for _, ip := range want {
					ok = ok && leaf.VerifyHostname(ip) == nil
				}
				if ok {
					return c, nil
				}
				if len(leaf.IPAddresses) < 20 {
					for _, ip := range leaf.IPAddresses {
						seen[ip.String()] = true
					}
				}
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return tls.Certificate{}, err
	}
	t := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "PNG Puppet on this PC"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(390 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: []string{"localhost"},
	}
	for ip := range seen {
		t.IPAddresses = append(t.IPAddresses, net.ParseIP(ip))
	}
	der, err := x509.CreateCertificate(rand.Reader, &t, &t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	out := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb})...)
	if err := writeFile(p, out); err != nil {
		return tls.Certificate{}, err
	}
	return tls.X509KeyPair(out, out)
}

func alreadyRunning(home string) bool {
	c := http.Client{Timeout: 700 * time.Millisecond}
	r, err := c.Get(home + "/api/hello")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 200))
	return strings.Contains(string(b), "pngpuppet")
}

func openBrowser(u string) {
	if os.Getenv("PNGPUPPET_NO_BROWSER") != "" {
		return
	}
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	case "darwin":
		exec.Command("open", u).Start()
	default:
		exec.Command("xdg-open", u).Start()
	}
}
