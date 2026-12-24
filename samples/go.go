// Small Go sample for Trich's samples Dir.
package main

import (
	"fmt"
	"strings"
)

const greeting = "hello"

type Greeter struct {
	Name string
}

func (g Greeter) Greet(times int) string {
	parts := make([]string, 0, times)
	for i := 0; i < times; i++ {
		parts = append(parts, fmt.Sprintf("%s, %s!", greeting, g.Name))
	}
	return strings.Join(parts, "\n")
}

func main() {
	g := Greeter{Name: "Trich"}
	fmt.Println(g.Greet(2))
}
