def helper(x):
    return x + 1


class Counter:
    def __init__(self, start):
        self.value = start

    def bump(self, delta):
        value = self.value + delta
        return value
