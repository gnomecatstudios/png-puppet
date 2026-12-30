//go:build !windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

// usbAdapters returns the index of every network adapter that is a phone on a cable.
func usbAdapters() map[int]bool {
	out := map[int]bool{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		driver, _ := os.Readlink("/sys/class/net/" + i.Name + "/device/driver")
		switch filepath.Base(driver) {
		case "rndis_host", "ipheth", "cdc_ncm":
			out[i.Index] = true
		default:
			if strings.HasPrefix(i.Name, "usb") {
				out[i.Index] = true
			}
		}
	}
	return out
}
