package main

import (
	"os"

	"trich/internal/contextscli"
)

func main() {
	os.Exit(contextscli.Main(os.Args, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
