package util

type Config struct {
	Name  string
	Count int
}

const DefaultCount = 3

var GlobalName = "demo"

func NewConfig(name string) Config {
	return Config{Name: name, Count: 0}
}

func (c *Config) Total() int {
	return c.Count + DefaultCount
}
