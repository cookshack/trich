; Production XML highlight refinements (appended after vendored query).

; CDATA content is string-like; ordinary character data stays plain via
; @markup mapping.
(CData) @string.cdata

; Broken syntax: ERROR nodes and direct children (vendor query captures ERROR).
(ERROR (_) @error)
