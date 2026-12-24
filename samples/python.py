"""Small Python sample: classes, comprehensions and formatting."""
from dataclasses import dataclass, field


@dataclass
class Greeter:
    name: str
    prefix: str = "hello"
    history: list[str] = field(default_factory=list)

    def greet(self, times: int = 1) -> str:
        lines = [f"{self.prefix}, {self.name}! #{i + 1}" for i in range(times)]
        self.history.extend(lines)
        return "\n".join(lines)


def fib(limit: int) -> list[int]:
    values = [0, 1]
    while len(values) < limit:
        values.append(values[-1] + values[-2])
    return values[:limit]


if __name__ == "__main__":
    greeter = Greeter("Trich")
    print(greeter.greet(2))
    print({"fib": fib(8), "count": len(greeter.history)})
