package main

import (
	"crypto/tls"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

// A phone that shares its internet over a cable (USB tethering on Android,
// Personal Hotspot on iPhone) shows up on this PC as a network adapter. The
// phone page works over that adapter just like over Wi-Fi.

// usbPhone matches the names Windows gives those adapters: "Remote NDIS based
// Internet Sharing Device" and "UsbNcm Host Device" (Android), "Apple Mobile
// Device Ethernet" (iPhone).
var usbPhone = regexp.MustCompile(`(?i)remote ndis|rndis|usbncm|apple mobile device`)

// watchNetwork tells the control page when a cable or network comes or goes.
func (a *app) watchNetwork() {
	lan, usb := lanIPs()
	for range time.Tick(2 * time.Second) {
		l, u := lanIPs()
		if slices.Equal(l, lan) && slices.Equal(u, usb) {
			continue
		}
		lan, usb = l, u
		a.mu.Lock()
		a.send(map[string]any{"type": "network"})
		a.mu.Unlock()
	}
}

// certs picks the certificate for the address a phone connects to. Phones pick
// a new cable address now and then. Those get a certificate of their own, so
// phones on Wi-Fi don't have to accept the warning again each time.
type certs struct {
	dir  string
	main tls.Certificate

	mu    sync.Mutex
	extra *tls.Certificate
}

func (c *certs) get(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	ad, ok := h.Conn.LocalAddr().(*net.TCPAddr)
	if !ok || ad.IP.To4() == nil || covers(&c.main, ad.IP.String()) {
		return &c.main, nil
	}
	ip := ad.IP.String()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.extra == nil || !covers(c.extra, ip) {
		e, err := loadCert(filepath.Join(c.dir, "certificate-usb.pem"), []string{ip})
		if err != nil {
			return nil, err
		}
		c.extra = &e
	}
	return c.extra, nil
}
