export const MAX = 10

export function add(a, b) {
  return a + b
}

export class Calc {
  constructor(base) {
    this.base = base
  }
  sum(x) {
    return add(this.base, x)
  }
}
