((identifier) @constant
 (#eq? @constant "greet"))
((identifier) @variable
 (#not-eq? @variable "greet"))
((identifier) @type
 (#match? @type "^(fmt|name)$"))
((identifier) @property
 (#not-match? @property "^(fmt|name|greet)$"))
((identifier) @meta
 (#any-of? @meta "x"))
((comment) @comment
 (#is-not? local))
