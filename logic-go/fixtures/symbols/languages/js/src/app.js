import { add, Calc } from './math.js'
import { helper } from 'demo-js/util'

export function run() {
  const calc = new Calc(1)
  return add(calc.sum(2), helper())
}
