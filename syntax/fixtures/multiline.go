package main

import "fmt"

var raw = `first line
second ✓ line
third line`

/* block comment
   second line */
func greet(name string) int {
	// trailing comment
	return len(name) + 1
}

func main() {
	var π = 3.14
	fmt.Println(greet("café ✓"), π)
}
