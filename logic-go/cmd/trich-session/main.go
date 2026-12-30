package main

import (
	"os"

	"trich/internal/launcher"
)

func main() {
	os.Exit(launcher.SessionMain(os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}
