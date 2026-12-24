export let tags = [
{"_type": "tag", "name": "foo", "path": "../gvm-libs/include/gvm/base/foo.h", "pattern": "/^int foo(int);$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "foo", "path": "../gvm-libs/src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "gvmd_callback", "path": "include/gvmd/callback.h", "pattern": "/^void gvmd_callback(void);$/", "kind": "function", "line": 1},
{"_type": "tag", "name": "gvmd_callback", "path": "src/callback.c", "pattern": "/^void gvmd_callback(void) {$/", "kind": "function", "line": 1},
{"_type": "tag", "name": "dup_fn", "path": "include/local_dup.h", "pattern": "/^int dup_fn(int);$/", "kind": "function", "line": 1},
{"_type": "tag", "name": "dup_fn", "path": "src/local.c", "pattern": "/^int dup_fn(int x) {$/", "kind": "function", "line": 1},
{"_type": "tag", "name": "scope_dup", "path": "src/scope.c", "pattern": "/flux/", "kind": "function", "scope": "alpha", "scopeKind": "namespace", "line": 1},
{"_type": "tag", "name": "scope_dup", "path": "src/scope.c", "pattern": "/flux/", "kind": "function", "scope": "beta", "scopeKind": "namespace", "line": 1},
{"_type": "tag", "name": "flux", "path": "src/scope.c", "pattern": "/flux/", "kind": "function", "scope": "alpha", "scopeKind": "namespace", "line": 1},
{"_type": "tag", "name": "flux", "path": "src/scope.c", "pattern": "/flux/", "kind": "function", "scope": "beta", "scopeKind": "namespace", "line": 1},
{"_type": "tag", "name": "comment_trap", "path": "src/comment_trap.c", "pattern": "/comment_trap/", "kind": "variable", "line": 3},
{"_type": "tag", "name": "pattern_only", "path": "src/pattern.c", "pattern": "/^void pattern_only(void)$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace"},
{"_type": "tag", "name": "explicit_col", "path": "src/pattern.c", "pattern": "/^void pattern_only(void)$/", "kind": "function", "line": 1, "col": 2},
{"_type": "tag", "name": "alpha", "path": "src/a.go", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3}
]
