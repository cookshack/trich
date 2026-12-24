; Production CMake highlight refinements (appended after vendored query).

; Numeric unquoted arguments.
((unquoted_argument) @number.value
 (#match? @number.value "^[0-9]+$"))

; Broken syntax: ERROR nodes and direct children.
(ERROR) @error
(ERROR (_) @error)
