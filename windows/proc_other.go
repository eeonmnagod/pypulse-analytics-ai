//go:build !windows

package main

import "os/exec"

func configureHiddenCmd(cmd *exec.Cmd) {}
