package main

import (
	"bufio"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The test program stands in for the floating window when it is started with --float.
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "--float" {
		if os.Getenv("FLOAT_FAILS") != "" {
			fmt.Println("no browser here")
			return
		}
		fmt.Println("ready")
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			setThrough(os.Args[2], in.Text() == "through true")
		}
		os.WriteFile(os.Args[2]+"/closed", nil, 0o600)
		return
	}
	os.Exit(m.Run())
}

func setThrough(dir string, through bool) {
	p := readPlace(dir)
	p.Through = through
	p.save(dir)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened: " + what)
		}
	}
}

func TestFloat(t *testing.T) {
	a := &app{dir: t.TempDir(), subs: map[*sub]bool{}}
	post := func(body string, code int, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		a.setFloat(w, httptest.NewRequest("POST", "/api/float", strings.NewReader(body)))
		if w.Code != code || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body)
		}
	}
	isOn := func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.float.On }

	t.Setenv("FLOAT_FAILS", "1")
	post(`{"on":true}`, 500, "no browser here")
	if isOn() {
		t.Fatal("on after failing")
	}
	os.Unsetenv("FLOAT_FAILS")

	post(`{"on":true}`, 200, `"on":true,"through":false`)
	post(`{"on":true,"through":true}`, 200, `"on":true,"through":true`)
	eventually(t, "the window hears the change", func() bool { return readPlace(a.dir).Through })
	post(`{"on":false}`, 200, `"on":false,"through":true`)
	eventually(t, "the window closes", func() bool { _, err := os.Stat(a.dir + "/closed"); return err == nil })

	// Opening again works, and a window that goes away by itself is noticed.
	post(`{"on":true}`, 200, `"on":true`)
	a.floatIn.Close()
	eventually(t, "the page hears it is gone", func() bool { return !isOn() })
}
