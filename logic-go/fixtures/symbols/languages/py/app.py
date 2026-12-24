from pkg.mod import helper, Counter


def run(seed):
    counter = Counter(seed)
    return helper(counter.bump(1))


def shadow_one(x):
    value = x
    return value


def shadow_two(x):
    value = x + 1
    return value
