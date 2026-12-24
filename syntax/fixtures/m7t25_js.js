// M7-T25 JavaScript query supplement fixture.
const MAX_COUNT = 4
const label = `count=${MAX_COUNT}`

class Box {
  constructor(value) {
    this.value = value
  }

  getValue() {
    return this.value
  }
}

const pick = (a, b) => a ? a : b
const ok = true
