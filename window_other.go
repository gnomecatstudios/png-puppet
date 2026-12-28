//go:build !windows

package main

import "os/exec"

func newWindow(c *exec.Cmd) {}
func useWindow()            {}
