; Production SQL highlight refinements (appended after vendored query).

; Vendor @literal marks every literal @string; dot-specific number/boolean
; overrides win over @string when the predicate matches.
((literal) @number.integer
 (#match? @number.integer "^[-+]?[0-9]+$"))
((literal) @number.float
 (#match? @number.float "^[-+]?([0-9]+[.][0-9]*|[.][0-9]+|[0-9]+[eE][-+]?[0-9]+)$"))
((literal) @boolean.literal
 (#match? @boolean.literal "^([Tt][Rr][Uu][Ee]|[Ff][Aa][Ll][Ss][Ee])$"))

; Broken syntax: ERROR nodes and direct children.
(ERROR) @error
(ERROR (_) @error)
