package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const appVersion = "1.11.0"

// buildMark sits inside the program file, so an update can be recognised (and
// its version read) without running it.
const buildMark = "PNGPUPPET-BUILD[" + appVersion + " " + runtime.GOOS + "/" + runtime.GOARCH + "]"

var markRE = regexp.MustCompile(`PNGPUPPET-BUILD\[(\d+\.\d+\.\d+) (\w+/\w+)\]`)

// Releases are read from here. Each needs a tag like v1.2.0 and the zip attached.
var updateAPI = "https://api.github.com/repos/gnomecatstudios/png-puppet/releases/latest"

const maxUpdate = 200 << 20

type release struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	url     string
	sum     string
}

func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3 && i < len(x) && i < len(y); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// latest returns nil when nothing has been published.
func latest() (*release, error) {
	req, err := http.NewRequest("GET", updateAPI, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PNG-Puppet/"+appVersion)
	c := http.Client{Timeout: 10 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		return nil, errors.New("Couldn't reach the update server. Check the internet connection.")
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return nil, nil
	}
	if t := limitedUntil(r); !t.IsZero() {
		return nil, fmt.Errorf("GitHub only allows a few update checks an hour from one internet connection, and they're used up. Try again after %s, or use Install from a file.", t.Local().Format("15:04"))
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("The update server answered with an error (%d). Try again later.", r.StatusCode)
	}
	var in struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
		return nil, errors.New("The update server sent something unreadable.")
	}
	v := strings.TrimPrefix(in.Tag, "v")
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		return nil, nil
	}
	for _, as := range in.Assets {
		sum, ok := strings.CutPrefix(as.Digest, "sha256:")
		if ok && strings.HasSuffix(strings.ToLower(as.Name), ".zip") {
			return &release{v, in.Body, as.URL, sum}, nil
		}
	}
	return nil, nil
}

// limitedUntil says when GitHub answers again, or zero if it isn't refusing
// because of too many requests.
func limitedUntil(r *http.Response) time.Time {
	if r.StatusCode != 403 && r.StatusCode != 429 {
		return time.Time{}
	}
	if s, err := strconv.Atoi(r.Header.Get("Retry-After")); err == nil {
		return time.Now().Add(time.Duration(s)*time.Second + time.Minute)
	}
	if s, err := strconv.ParseInt(r.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && r.Header.Get("X-RateLimit-Remaining") == "0" {
		return time.Unix(s, 0).Add(time.Minute)
	}
	return time.Time{}
}

// lastCheck keeps the answer for an hour, so opening the page over and over
// doesn't use up GitHub's limit.
var lastCheck struct {
	sync.Mutex
	at  time.Time
	rel *release
	err error
}

func latestCached(fresh bool) (*release, error) {
	c := &lastCheck
	c.Lock()
	defer c.Unlock()
	if fresh || c.at.IsZero() || time.Since(c.at) > time.Hour {
		c.rel, c.err = latest()
		c.at = time.Now()
	}
	return c.rel, c.err
}

func (rel *release) download() ([]byte, error) {
	c := http.Client{Timeout: 10 * time.Minute}
	r, err := c.Get(rel.url)
	if err != nil {
		return nil, errors.New("The download failed. Check the internet connection.")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("The download failed (%d).", r.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxUpdate))
	if err != nil {
		return nil, errors.New("The download was cut off. Try again.")
	}
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) != strings.ToLower(rel.sum) {
		return nil, errors.New("The download was damaged, so it wasn't installed. Try again.")
	}
	return b, nil
}

// programIn finds a PNG Puppet program for this kind of PC in a zip or a bare program file.
func programIn(b []byte) (prog []byte, version string, err error) {
	files := [][]byte{b}
	if bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		files = nil
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return nil, "", errors.New("That zip is damaged.")
		}
		for _, f := range z.File {
			if !strings.HasPrefix(path.Base(f.Name), "PNG Puppet") || f.FileInfo().IsDir() || f.UncompressedSize64 > maxUpdate {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, "", errors.New("That zip is damaged.")
			}
			p, err := io.ReadAll(io.LimitReader(rc, maxUpdate))
			rc.Close()
			if err != nil {
				return nil, "", errors.New("That zip is damaged.")
			}
			files = append(files, p)
		}
	}
	magic := map[string]string{"windows": "MZ", "linux": "\x7fELF"}[runtime.GOOS]
	for _, p := range files {
		m := markRE.FindSubmatch(p)
		if m != nil && string(m[2]) == runtime.GOOS+"/"+runtime.GOARCH && bytes.HasPrefix(p, []byte(magic)) {
			return p, string(m[1]), nil
		}
	}
	return nil, "", errors.New("That file isn't a PNG Puppet update. Choose the PNG Puppet zip or exe (version 1.1.0 or later).")
}

// swap puts the new program where this one is. A running program can't be
// overwritten on Windows, but it can be renamed.
func swap(prog []byte) (exe string, undo func(), err error) {
	exe, err = os.Executable()
	if err != nil {
		return "", nil, err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	next, old := exe+".new", exe+".old"
	os.Remove(old)
	if err := os.WriteFile(next, prog, 0o755); err != nil {
		os.Remove(next)
		return "", nil, fmt.Errorf("Couldn't write to the PNG Puppet folder (%w).", err)
	}
	if err := os.Rename(exe, old); err != nil {
		os.Remove(next)
		return "", nil, fmt.Errorf("Couldn't replace the old version (%w).", err)
	}
	if err := os.Rename(next, exe); err != nil {
		os.Rename(old, exe)
		os.Remove(next)
		return "", nil, fmt.Errorf("Couldn't replace the old version (%w).", err)
	}
	return exe, func() { os.Remove(exe); os.Rename(old, exe) }, nil
}

func (a *app) install(w http.ResponseWriter, b []byte) {
	prog, v, err := programIn(b)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	exe, undo, err := swap(prog)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	cmd := exec.Command(exe, "--updated")
	newWindow(cmd)
	if err := cmd.Start(); err != nil {
		undo()
		fail(w, 500, "The new version couldn't start, so the old one was kept.")
		return
	}
	reply(w, 200, map[string]string{"version": v})
	fmt.Println("Updating to version " + v + "…")
	// The new copy waits for this one to let go of the ports.
	time.AfterFunc(700*time.Millisecond, func() { os.Exit(0) })
}

// removeOld clears the replaced program once this one is up and running.
func removeOld() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	for i := 0; i < 20; i++ {
		if err := os.Remove(exe + ".old"); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func pcOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			fail(w, 403, "only on the PC")
			return
		}
		next(w, r)
	}
}

func (a *app) checkUpdate(w http.ResponseWriter, r *http.Request) {
	rel, err := latestCached(r.URL.Query().Get("quiet") == "")
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	if rel != nil && !newer(rel.Version, appVersion) {
		rel = nil
	}
	reply(w, 200, map[string]any{"version": appVersion, "update": rel})
}

func (a *app) installLatest(w http.ResponseWriter, r *http.Request) {
	if !a.updating.TryLock() {
		fail(w, 409, "An update is already being installed.")
		return
	}
	defer a.updating.Unlock()
	rel, err := latest()
	if err == nil && (rel == nil || !newer(rel.Version, appVersion)) {
		err = errors.New("There is no newer version.")
	}
	var b []byte
	if err == nil {
		b, err = rel.download()
	}
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	a.install(w, b)
}

func (a *app) installFile(w http.ResponseWriter, r *http.Request) {
	if !a.updating.TryLock() {
		fail(w, 409, "An update is already being installed.")
		return
	}
	defer a.updating.Unlock()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpdate))
	if err != nil {
		fail(w, 413, "That file is too big to be a PNG Puppet update.")
		return
	}
	a.install(w, b)
}
