package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// usbAdapters returns the index of every network adapter that is a phone on a cable.
func usbAdapters() map[int]bool {
	out := map[int]bool{}
	size := uint32(16 << 10)
	for range [4]int{} { // the list can grow between two calls
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, 0, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return out
		}
		for a := first; a != nil; a = a.Next {
			if usbPhone.MatchString(windows.UTF16PtrToString(a.Description)) {
				out[int(a.IfIndex)] = true
			}
		}
		return out
	}
	return out
}
