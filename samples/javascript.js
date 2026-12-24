// Small JavaScript sample: closures, arrays and a simple formatter.
const greetings = ['hello', 'hi', 'hey'];

function makeGreeter(prefix) {
  const history = [];
  return (name, index = 0) => {
    const line = `${prefix}, ${name}! (${index + 1})`;
    history.push(line);
    return line;
  };
}

class Counter {
  #value = 0;

  increment(step = 1) {
    this.#value += step;
    return this.#value;
  }
}

const greet = makeGreeter(greetings[0]);
const counter = new Counter();

for (let i = 0; i < 3; i++) {
  console.log(greet('Trich', counter.increment()));
}
console.log(JSON.stringify({ greetings, value: counter.increment(2) }));
