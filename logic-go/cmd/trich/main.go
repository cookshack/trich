package main

import (
	"os"

	"trich/internal/launcher"
)

func main() {
	os.Exit(launcher.Main(os.Args, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
