; M7-T25 additive Go highlight refinements (appended after vendored query).
; Vendor files under ../syntax/vendor/ stay pinned and unmodified.

; Package name is a namespace/package identifier, not plain.
(package_clause (package_identifier) @type)

; Const declaration names are constants (first..fourth name per const_spec;
; later names stay variable if a spec exceeds four).
(const_spec . (identifier) @constant)
(const_spec . (identifier) "," (identifier) @constant)
(const_spec . (identifier) "," (identifier) "," (identifier) @constant)
(const_spec . (identifier) "," (identifier) "," (identifier) "," (identifier) @constant)

; Rune literals are character constants, not ordinary strings; dot-specificity
; beats vendor @string.
(rune_literal) @constant.rune

; Broken syntax: ERROR nodes and their direct children, plus the malformed
; comment recovery shape (/* ... -> unary * with ERROR and operand).
(ERROR) @error
(ERROR (_) @error)
(ERROR [ "{" "}" "(" ")" "[" "]" ] @error)
(unary_expression "*" @error (ERROR) @error operand: (identifier) @error) @error

; Punctuation/delimiter consistency with C (one alternation, no explosion).
[ "(" ")" "[" "]" "{" "}" "," "." ";" ":" ] @delimiter
