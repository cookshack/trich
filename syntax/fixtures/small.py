"""Python sample for production syntax tests."""

import os
from pathlib import Path

MAX_ITEMS = 32
TRUE_VALUE = True


class Greeter:
    """Greets people."""

    def __init__(self, name):
        self.name = name

    def greet(self, count=1):
        # Build a greeting with an f-string.
        message = f"hello {self.name} ({count})"
        numbers = [i * 2 for i in range(MAX_ITEMS) if i % 2 == 0]
        return message, numbers, None


def add(a, b):
    total = a + b
    return total


greeter = Greeter("Ada")
print(add(1, 2), greeter.greet(), len(os.listdir(Path("."))))
