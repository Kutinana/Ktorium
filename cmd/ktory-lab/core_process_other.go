//go:build !windows

package main

import "os/exec"

func configureCoreProcess(_ *exec.Cmd) {}
