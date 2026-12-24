; M7-T25 additive JavaScript highlight refinements (appended after vendored query).
; Vendor files under vendor/ stay pinned and unmodified.

; Class declarations/expressions name a type.
(class_declaration name: (identifier) @type)
(class name: (identifier) @type)

; Uppercase/shouty identifiers are constants (more specific than vendor
; @constructor so class rank/dot precedence keeps them constant).
((identifier) @constant.value
 (#match? @constant.value "^[A-Z_][A-Z0-9_]+$"))

; Broken syntax: ERROR nodes and direct children; malformed punctuation.
(ERROR) @error
(ERROR (_) @error)
(ERROR [ "{" "}" "(" ")" "[" "]" ] @error)

; Punctuation not covered by the vendored operator list (ternary/colon/spread).
[ ":" "?" "..." ] @operator

; JSX elements (.jsx files share the JavaScript grammar).
(jsx_opening_element (identifier) @type)
(jsx_closing_element (identifier) @type)
(jsx_self_closing_element (identifier) @type)
(jsx_attribute (property_identifier) @property)
(jsx_opening_element [ "<" ">" ] @delimiter)
(jsx_closing_element [ "</" ">" ] @delimiter)
(jsx_self_closing_element [ "<" "/>" ] @delimiter)
