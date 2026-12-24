"""M7-T25 Python query supplement fixture."""
MAX_COUNT = 4


class Box:
    def __init__(self, value):
        self.value = value

    def label(self):
        return f"value={self.value}"


pick = lambda a, b: a if a else b
ok = True
