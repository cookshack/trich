package main

import (
	"os"

	"trich/internal/buildcli"
)

func main() {
	os.Exit(buildcli.Main(os.Args, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
