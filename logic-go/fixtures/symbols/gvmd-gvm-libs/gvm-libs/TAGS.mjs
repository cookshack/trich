export let tags = [
{"_type": "tag", "name": "foo", "path": "include/gvm/base/foo.h", "pattern": "/^int foo(int);$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "foo", "path": "src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "dup_fn", "path": "src/dup.c", "pattern": "/^int dup_fn(int x) {$/", "kind": "function", "line": 1}
]
