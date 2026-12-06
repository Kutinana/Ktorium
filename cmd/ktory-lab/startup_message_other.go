//go:build !windows

package main

import (
	"fmt"
	"log"
	"os"
)

func showStartupMessage(message string) {
	fmt.Fprintln(os.Stderr, message)
}

func reportStartupError(err error) {
	log.Print(err)
}
