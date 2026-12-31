; M7-T25 additive C highlight refinements (appended after vendored query).
; Vendor files under ../syntax/vendor/ stay pinned and unmodified.

; Preprocessor directives, include paths, macro names/params and args map to
; preprocessor instead of keyword/string/constant/function.
"#include" @preprocessor.directive
"#define" @preprocessor.directive
"#elif" @preprocessor.directive
"#else" @preprocessor.directive
"#endif" @preprocessor.directive
"#if" @preprocessor.directive
"#ifdef" @preprocessor.directive
"#ifndef" @preprocessor.directive
(preproc_directive) @preprocessor.directive
(preproc_include) @preprocessor.line
(preproc_def) @preprocessor.line
(preproc_function_def) @preprocessor.line
(preproc_include path: (system_lib_string) @preprocessor.path)
(preproc_include path: (string_literal) @preprocessor.path)
(preproc_include path: (identifier) @preprocessor.path)
(preproc_def name: (identifier) @preprocessor.macro.name)
(preproc_function_def name: (identifier) @preprocessor.macro.name)
(preproc_params (identifier) @preprocessor.param)
(preproc_arg) @preprocessor.arg

; Character literals are character constants, not numbers.
(char_literal) @constant.char

; Punctuation/delimiter consistency with Go (vendor already maps . and ;).
[ "(" ")" "[" "]" "{" "}" "," ":" ] @delimiter

; Broken syntax: ERROR nodes and direct children; malformed punctuation.
(ERROR) @error
(ERROR (_) @error)
(ERROR [ "{" "}" "(" ")" "[" "]" ] @error)
