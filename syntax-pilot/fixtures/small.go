package main

import "fmt"

// greet prints a message.
func greet(name string) int {
	x := 42
	fmt.Println("hello, " + name, x)
	return x
}
