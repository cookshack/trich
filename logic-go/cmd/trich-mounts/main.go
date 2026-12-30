package main

import (
	"os"

	"trich/internal/mountscli"
)

func main() {
	os.Exit(mountscli.Main(os.Args, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
