package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOnlineUpdate(t *testing.T) {
	body, digest, code := []byte("zip"), "", 200
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	mux.HandleFunc("/r", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"tag_name":"v9.10.0","body":"notes","assets":[{"name":"a.txt","digest":"sha256:00"},{"name":"PNG-Puppet.zip","browser_download_url":"%s/f","digest":"sha256:%s"}]}`, s.URL, digest)
	})
	mux.HandleFunc("/f", func(w http.ResponseWriter, r *http.Request) { w.Write(body) })
	updateAPI = s.URL + "/r"
	sum := sha256.Sum256(body)
	digest = hex.EncodeToString(sum[:])
	rel, err := latest()
	if err != nil || rel == nil || rel.Version != "9.10.0" {
		t.Fatal(rel, err)
	}
	if b, err := rel.download(); err != nil || string(b) != "zip" {
		t.Fatal(err)
	}
	body = []byte("tampered")
	if _, err := rel.download(); err == nil {
		t.Fatal("a changed download was accepted")
	}
	code = 404
	if rel, err := latest(); rel != nil || err != nil {
		t.Fatal("nothing published should not be an error")
	}
	if !newer("1.10.0", "1.9.9") || newer("1.1.0", "1.1.0") || newer("1.0.9", "1.1.0") {
		t.Fatal("version order")
	}
}

func TestUpdateLimit(t *testing.T) {
	calls := 0
	header, code := map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1700000000"}, 403
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(code)
	}))
	defer s.Close()
	defer func(u string) { updateAPI = u; lastCheck.at = time.Time{} }(updateAPI)
	updateAPI, lastCheck.at = s.URL, time.Time{}
	want := func(part string) {
		t.Helper()
		if _, err := latest(); err == nil || !strings.Contains(err.Error(), part) {
			t.Fatal(err)
		}
	}
	want("Try again after " + time.Unix(1700000060, 0).Format("15:04"))
	header, code = map[string]string{"Retry-After": "60"}, 429
	want("Try again after")
	header, code = nil, 403 // refused for another reason
	want("(403)")

	calls = 0
	for i := 0; i < 3; i++ {
		latestCached(false)
	}
	if calls != 1 {
		t.Fatal("page visits asked GitHub", calls, "times")
	}
	if latestCached(true); calls != 2 {
		t.Fatal("the button didn't ask again")
	}
}
