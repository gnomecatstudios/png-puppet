package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The optional password for ending the stream from a phone. It is set on the
// PC, which never needs it itself. Only a salted hash is kept.

const (
	maxPassword = 100
	maxWrong    = 5
	wrongPause  = time.Minute
)

func (a *app) passwordFile() string { return filepath.Join(a.dir, "end-password.txt") }

// hashPassword is PBKDF2 with HMAC-SHA256 and one block, slow on purpose.
func hashPassword(password string, salt []byte) []byte {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write(salt)
	mac.Write(binary.BigEndian.AppendUint32(nil, 1))
	u := mac.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < 200_000; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(u[:0])
		subtle.XORBytes(out, out, u)
	}
	return out
}

func sealPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(hashPassword(password, salt)), nil
}

// passwordFits says no to everything when the saved text is damaged.
func passwordFits(saved, password string) bool {
	s, h, _ := strings.Cut(saved, ":")
	salt, err1 := hex.DecodeString(s)
	hash, err2 := hex.DecodeString(h)
	if err1 != nil || err2 != nil || len(hash) != sha256.Size || len(password) > maxPassword {
		return false
	}
	return subtle.ConstantTimeCompare(hash, hashPassword(password, salt)) == 1
}

func (a *app) loadPassword() error {
	b, err := os.ReadFile(a.passwordFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	a.endPass, a.locked = strings.TrimSpace(string(b)), true
	return nil
}

// setPassword sets the password, or removes it when it is empty.
func (a *app) setPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) != nil || len(in.Password) > maxPassword {
		fail(w, 400, "That password is too long.")
		return
	}
	a.passing.Lock()
	defer a.passing.Unlock()
	saved, err := "", error(nil)
	if in.Password == "" {
		if err = os.Remove(a.passwordFile()); errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
	} else if saved, err = sealPassword(in.Password); err == nil {
		err = writeFile(a.passwordFile(), []byte(saved))
	}
	if err != nil {
		fail(w, 500, "could not save: "+err.Error())
		return
	}
	a.wrong = 0
	a.mu.Lock()
	defer a.mu.Unlock()
	a.endPass, a.locked = saved, saved != ""
	a.send(map[string]any{"type": "obs", "obs": a.obs(), "locked": a.locked})
	reply(w, 200, map[string]bool{"locked": a.locked})
}

// mayEnd checks the password of a phone that wants to end the stream, and
// answers the request itself when it may not. Tries are checked one at a time,
// with a pause after a few wrong ones, so the password can't be guessed.
func (a *app) mayEnd(w http.ResponseWriter, r *http.Request) bool {
	if r.TLS == nil {
		return true // this PC
	}
	var in struct{ Password string }
	json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in) // no body means no password
	a.passing.Lock()
	defer a.passing.Unlock()
	a.mu.Lock()
	saved, locked := a.endPass, a.locked
	a.mu.Unlock()
	switch {
	case !locked:
		return true
	case in.Password == "":
		fail(w, 401, "Enter the password to end the stream.")
		return false
	case a.wrong >= maxWrong && time.Since(a.wrongAt) < wrongPause:
		fail(w, 429, "Too many wrong passwords. Wait a minute, or end the stream on the PC.")
		return false
	}
	if a.wrong >= maxWrong {
		a.wrong = 0 // the pause is over
	}
	if !passwordFits(saved, in.Password) {
		a.wrong++
		a.wrongAt = time.Now()
		fail(w, 401, "That password is wrong.")
		return false
	}
	a.wrong = 0
	return true
}
