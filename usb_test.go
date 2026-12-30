package main

import (
	"crypto/tls"
	"net"
	"path/filepath"
	"testing"
)

func TestUSBPhoneNames(t *testing.T) {
	for name, want := range map[string]bool{
		"Remote NDIS based Internet Sharing Device":     true,
		"SAMSUNG Mobile USB Remote NDIS Network Device": true,
		"UsbNcm Host Device #2":                         true,
		"Apple Mobile Device Ethernet":                  true,
		"Intel(R) Wi-Fi 6 AX200 160MHz":                 false,
		"Realtek USB GbE Family Controller":             false,
		"VirtualBox Host-Only Ethernet Adapter":         false,
	} {
		if usbPhone.MatchString(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

type fakeConn struct {
	net.Conn
	ip string
}

func (f fakeConn) LocalAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP(f.ip)} }

func TestCableKeepsWifiCertificate(t *testing.T) {
	dir := t.TempDir()
	first, err := loadCert(filepath.Join(dir, "certificate.pem"), []string{"192.168.1.5"})
	if err != nil {
		t.Fatal(err)
	}
	c := &certs{dir: dir, main: first}
	get := func(c *certs, ip string) *tls.Certificate {
		t.Helper()
		got, err := c.get(&tls.ClientHelloInfo{Conn: fakeConn{ip: ip}})
		if err != nil || !covers(got, ip) {
			t.Fatal("no certificate for", ip, err)
		}
		return got
	}
	same := func(a, b *tls.Certificate) bool { return string(a.Certificate[0]) == string(b.Certificate[0]) }
	if !same(get(c, "192.168.1.5"), &first) {
		t.Fatal("Wi-Fi got another certificate")
	}
	cable := get(c, "172.20.10.2")
	if same(cable, &first) || !same(get(c, "192.168.1.5"), &first) {
		t.Fatal("the cable changed the Wi-Fi certificate")
	}
	// The next start must use the same ones, or phones have to accept them again.
	again, err := loadCert(filepath.Join(dir, "certificate.pem"), []string{"192.168.1.5"})
	if err != nil || !same(&again, &first) {
		t.Fatal("the Wi-Fi certificate changed after a restart", err)
	}
	if !same(get(&certs{dir: dir, main: again}, "172.20.10.2"), cable) {
		t.Fatal("the cable certificate changed after a restart")
	}
}
