//go:build !unix

package main

import "os/exec"

// killGroupOnCancel keeps the default: only the shell is killed. The desktop app runs on macOS only.
func killGroupOnCancel(*exec.Cmd) {}
