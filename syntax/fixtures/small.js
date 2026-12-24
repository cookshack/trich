// JavaScript sample for production syntax tests.
import { readFile } from 'node:fs'

const MAX_ITEMS = 32
const greeting = `hello ${name}!`

class Greeter {
  constructor(name) {
    this.name = name
  }

  greet(count = 1) {
    const pattern = /[a-z]+/g
    return `${greeting} ${count} ${pattern.source}`
  }
}

function add(a, b) {
  return a + b
}

const arrow = (x) => x * 2
console.log(add(1, 2), new Greeter('Ada').greet(), true, null, arrow)
