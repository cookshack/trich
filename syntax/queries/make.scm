; Production Make highlight refinements (appended after vendored query).

; Assignment/reference names are constants; dot specificity beats vendor
; @string on the same (word) span.
(variable_assignment
  name: (word) @constant.variable)
(variable_reference
  (word) @constant.variable)

; Numeric assignment values override vendor @string via dot specificity.
((text) @number.value
 (#match? @number.value "^[0-9]+([.][0-9]+)*$"))
((raw_text) @number.value
 (#match? @number.value "^[0-9]+([.][0-9]+)*$"))

; Broken syntax: ERROR nodes and direct children.
(ERROR) @error
(ERROR (_) @error)
