package main

import (
	"os"

	logic "trich"
)

func main() {
	os.Exit(logic.TrichDevMain(os.Args, os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
