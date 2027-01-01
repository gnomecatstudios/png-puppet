package main

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHashPassword(t *testing.T) { // made with Python's hashlib.pbkdf2_hmac
	if got := hex.EncodeToString(hashPassword("secret", []byte("salt"))); got != "c6ef12e501ecc95448efd773450d47f5f48acf274a0672226e8ca7f75d242e59" {
		t.Errorf("got %s", got)
	}
}

func TestEndPassword(t *testing.T) {
	a := &app{dir: t.TempDir(), subs: map[*sub]bool{}}
	h := a.routes()
	post := func(what, url, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", url, strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", what, w.Code, want)
		}
	}
	const pc, phone = "http://localhost:8787", "https://192.168.1.2:8443"
	const end, set = "/api/obs/end", "/api/obs/password"
	// 409 means the password was fine, but OBS isn't streaming.
	post("no password set", phone+end, "", 409)
	post("a phone can't set it", phone+set, `{"password":"x"}`, 403)
	post("set", pc+set, `{"password":"cat nap"}`, 200)
	post("phone without it", phone+end, "", 401)
	post("phone with it", phone+end, `{"password":"cat nap"}`, 409)
	post("the PC needs none", pc+end, "", 409)
	if b, err := os.ReadFile(a.passwordFile()); err != nil || strings.Contains(string(b), "cat nap") {
		t.Errorf("saved as %q (%v)", b, err)
	}

	again := &app{dir: a.dir}
	if err := again.loadPassword(); err != nil || !again.locked || !passwordFits(again.endPass, "cat nap") {
		t.Error("lost after a restart")
	}
	if passwordFits("damaged", "") || passwordFits(":", "") {
		t.Error("a damaged file lets phones in")
	}

	for i := 0; i < maxWrong; i++ {
		post("wrong", phone+end, `{"password":"dog"}`, http.StatusUnauthorized)
	}
	post("right one during the pause", phone+end, `{"password":"cat nap"}`, 429)
	post("the PC during the pause", pc+end, "", 409)
	a.wrongAt = time.Now().Add(-2 * wrongPause)
	post("after the pause", phone+end, `{"password":"cat nap"}`, 409)
	post("remove", pc+set, `{"password":""}`, 200)
	post("removed", phone+end, "", 409)
}
