package main

import "example.com/demo/pkg/util"

func main() {
	c := util.NewConfig(util.GlobalName)
	_ = c.Total()
	helper(c.Count)
}

func helper(v int) int {
	return v
}
