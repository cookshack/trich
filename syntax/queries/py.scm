; M7-T25 additive Python highlight refinements (appended after vendored query).
; Vendor files under vendor/ stay pinned and unmodified.

; Class names are types.
(class_definition name: (identifier) @type)

; Uppercase identifiers are constants (more specific than vendor @constructor
; so dot precedence keeps them constant).
((identifier) @constant.value
 (#match? @constant.value "^[A-Z][A-Z_]*$"))

; Punctuation/delimiter consistency with Go/C/JS.
[ "(" ")" "[" "]" "{" "}" "," "." ":" ";" ] @delimiter

; Broken syntax: ERROR nodes and direct children; malformed punctuation.
(ERROR) @error
(ERROR (_) @error)
(ERROR [ "(" ")" "[" "]" "{" "}" ":" ] @error)
