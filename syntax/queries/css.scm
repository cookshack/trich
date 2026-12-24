; Production CSS highlight refinements (appended after vendored query).

; Selectors: class and id names are constants, pseudo selectors are keywords,
; type/tag selectors keep the vendor @tag -> type mapping, attributes keep the
; vendor @attribute -> variable mapping.
(class_name) @constant.selector
(id_name) @constant.selector
(pseudo_class_selector (class_name) @keyword.pseudo)
(pseudo_element_selector (tag_name) @keyword.pseudo)
(attribute_selector (attribute_name) @variable.attribute)

; Properties: dot-specific precedence over vendor @property; custom properties
; (--*) are constants.
(property_name) @variable.property
((property_name) @constant.custom-property
 (#match? @constant.custom-property "^--"))
((plain_value) @constant.custom-property
 (#match? @constant.custom-property "^--"))

; Values: hex colors and common CSS value keywords are constants; strings keep
; @string, numbers keep @number, units keep vendor @type, functions keep
; @function and !important keeps @keyword.
(color_value) @constant.color.value
((plain_value) @constant.value
 (#any-of? @constant.value
   "auto" "none" "inherit" "initial" "unset" "revert" "revert-layer"
   "block" "inline" "inline-block" "flex" "grid" "contents" "relative"
   "absolute" "fixed" "sticky" "static" "bold" "normal" "italic"
   "transparent" "currentcolor" "hidden" "visible" "scroll" "nowrap" "wrap"
   "row" "column" "center" "left" "right" "top" "bottom" "solid" "dashed"
   "dotted" "double"))

; At-rules, keyframe selectors and keyframe names.
(keyframes_name) @function.keyframes
(at_keyword) @keyword.at-rule
(important) @keyword.important
(from) @keyword
(to) @keyword

; Comments parsed as JS-style // extras (PostCSS) use the comment class too.
(js_comment) @comment

; Punctuation not covered by the vendor query (attribute-selector brackets).
[
  "["
  "]"
] @punctuation.bracket

; Broken syntax: ERROR nodes and direct children.
(ERROR) @error
(ERROR (_) @error)
