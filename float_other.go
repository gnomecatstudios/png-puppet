//go:build !windows

package main

import (
	"fmt"
	"os/exec"
)

const canFloat = false

func hideConsole(c *exec.Cmd) {}

func runFloat(dir string, through bool) {
	fmt.Println("The floating window only works on Windows.")
}
