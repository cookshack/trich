package main

import (
	"os"

	"trich/internal/trichserve"
)

func main() {
	os.Exit(trichserve.Main(os.Args, os.Environ(), os.Stdout, os.Stderr))
}
