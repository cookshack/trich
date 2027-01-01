package trichcontract

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Go port of the `check` command subset of contracts/trich-contract.mjs:
// validate + verify canonical formatting, matching its stdout/stderr text and
// exit codes (0 ok, 1 validation/format failure, 2 CLI usage).

var usageText = strings.Join([]string{
	"usage: trich-contract.mjs <command> [options] <paths...>",
	"",
	"commands:",
	"  validate [--format NAME] <paths...>   validate scenario/state/frame/trace files",
	"  fmt [--check|--write] [--format NAME] <paths...>",
	"                                         pretty-print; --check verifies canonical bytes",
	"  check <paths...>                      validate + verify canonical formatting",
	"  replay [--backend stub|oracle] [--trace PATH] <scenario.scn>",
	"                                         replay a scenario against the stub model",
	"  help                                  show this help",
	"",
	"formats (extension): scenario (.scn), state (.state), frame (.frame), trace (.trace)",
	"files ending in .bad or with an unknown extension need --format when named directly",
}, "\n")

type OutputLine struct {
	Stream string // "stdout" or "stderr"
	Text   string
}

type CheckResult struct {
	ExitCode int
	Lines    []OutputLine
}

func (r CheckResult) Stdout() string {
	var b strings.Builder
	for _, line := range r.Lines {
		if line.Stream == "stdout" {
			b.WriteString(line.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (r CheckResult) Stderr() string {
	var b strings.Builder
	for _, line := range r.Lines {
		if line.Stream == "stderr" {
			b.WriteString(line.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (r CheckResult) LogLines() []string {
	out := make([]string, 0, len(r.Lines))
	for _, line := range r.Lines {
		out = append(out, line.Text)
	}
	return out
}

type fileEntry struct {
	path string
	err  *ValidationError
}

func nodeIOError(op, path string, err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "ENOENT: no such file or directory, " + op + " '" + path + "'"
	}
	if errors.Is(err, fs.ErrPermission) {
		return "EACCES: permission denied, " + op + " '" + path + "'"
	}
	return err.Error()
}

func isKnownExt(path string) bool {
	for _, entry := range formatByExtOrdered {
		if strings.HasSuffix(path, entry.Ext) {
			return true
		}
	}
	return false
}

func collectFiles(inputs []string) ([]fileEntry, error) {
	out := []fileEntry{}
	for _, input := range inputs {
		stat, err := os.Stat(input)
		if err != nil {
			out = append(out, fileEntry{path: input, err: &ValidationError{
				File: input, Line: 1, Col: 1, Code: "E_IO", Message: nodeIOError("stat", input, err),
			}})
			continue
		}
		if stat.IsDir() {
			entries, err := os.ReadDir(input)
			if err != nil {
				out = append(out, fileEntry{path: input, err: &ValidationError{
					File: input, Line: 1, Col: 1, Code: "E_IO", Message: nodeIOError("scandir", input, err),
				}})
				continue
			}
			for _, entry := range entries {
				full := filepath.Join(input, entry.Name())
				st, err := os.Stat(full)
				if err != nil {
					out = append(out, fileEntry{path: full, err: &ValidationError{
						File: full, Line: 1, Col: 1, Code: "E_IO", Message: nodeIOError("stat", full, err),
					}})
					continue
				}
				if st.IsDir() {
					nested, _ := collectFiles([]string{full})
					out = append(out, nested...)
				} else if isKnownExt(full) {
					out = append(out, fileEntry{path: full})
				}
			}
		} else {
			out = append(out, fileEntry{path: input})
		}
	}
	return out, nil
}

type readResult struct {
	text   string
	errors []ValidationError
}

func readFileEntry(entry fileEntry) readResult {
	if entry.err != nil {
		return readResult{errors: []ValidationError{*entry.err}}
	}
	data, err := os.ReadFile(entry.path)
	if err != nil {
		return readResult{errors: []ValidationError{{
			File: entry.path, Line: 1, Col: 1, Code: "E_IO", Message: nodeIOError("open", entry.path, err),
		}}}
	}
	return readResult{text: string(data)}
}

func isFormatName(name string) bool {
	for _, f := range Formats {
		if f == name {
			return true
		}
	}
	return false
}

type resolvedFormat struct {
	format string
	err    *ValidationError
}

func resolveFormat(file, override string) resolvedFormat {
	if override != "" {
		if !isFormatName(override) {
			return resolvedFormat{err: &ValidationError{
				File: file, Line: 1, Col: 1, Code: "E_CLI_USAGE",
				Message: "unknown --format " + JSONString(override) + "; expected one of " + strings.Join(Formats, ", "),
			}}
		}
		return resolvedFormat{format: override}
	}
	format := DetectFormat(file)
	if format == "" {
		return resolvedFormat{err: &ValidationError{
			File: file, Line: 1, Col: 1, Code: "E_FORMAT_UNKNOWN",
			Message: "cannot infer format from extension; use --format scenario|state|frame|trace",
		}}
	}
	return resolvedFormat{format: format}
}

type validatedEntry struct {
	file    string
	errors  []ValidationError
	text    string
	format  string
	hasText bool
}

func validateOne(entry fileEntry, formatOverride string) validatedEntry {
	file := entry.path
	read := readFileEntry(entry)
	if len(read.errors) > 0 {
		return validatedEntry{file: file, errors: read.errors}
	}
	resolved := resolveFormat(file, formatOverride)
	if resolved.err != nil {
		return validatedEntry{file: file, errors: []ValidationError{*resolved.err}, text: read.text, hasText: true}
	}
	errs := ValidateText(read.text, resolved.format, file)
	return validatedEntry{file: file, errors: errs, text: read.text, format: resolved.format, hasText: true}
}

type formattedResult struct {
	formatted string
	errors    []ValidationError
}

func formatOne(result validatedEntry) formattedResult {
	if len(result.errors) > 0 {
		return formattedResult{errors: result.errors}
	}
	forms, perr := ParseSexpr(result.text)
	if perr != nil {
		line := perr.Line
		if line == 0 {
			line = 1
		}
		col := perr.Col
		if col == 0 {
			col = 1
		}
		code := perr.Code
		if code == "" {
			code = "E_PARSE"
		}
		return formattedResult{errors: []ValidationError{{
			File: result.file, Line: line, Col: col, Code: code, Message: perr.Message,
		}}}
	}
	if len(forms) == 0 {
		// validateText already rejected empty input; keep a defensive error.
		return formattedResult{errors: []ValidationError{{
			File: result.file, Line: 1, Col: 1, Code: "E_PARSE_EMPTY", Message: "empty document",
		}}}
	}
	return formattedResult{formatted: FormatSexpr(forms[0])}
}

// Check implements `trich-contract.mjs check [--format NAME] <paths...>`.
func Check(args []string) CheckResult {
	result := CheckResult{}
	appendErr := func(e ValidationError) {
		result.Lines = append(result.Lines, OutputLine{Stream: "stderr", Text: e.format()})
	}
	appendOut := func(text string) {
		result.Lines = append(result.Lines, OutputLine{Stream: "stdout", Text: text})
	}

	formatIndex := -1
	for i, a := range args {
		if a == "--format" {
			formatIndex = i
			break
		}
	}
	formatOverride := ""
	var paths []string
	if formatIndex >= 0 {
		if formatIndex+1 < len(args) {
			formatOverride = args[formatIndex+1]
		}
		for i, a := range args {
			if i == formatIndex || i == formatIndex+1 {
				continue
			}
			paths = append(paths, a)
		}
	} else {
		for _, a := range args {
			if a == "--format" {
				continue
			}
			paths = append(paths, a)
		}
	}

	if len(paths) == 0 {
		// The CLI writes a bare usage line without file:line:col prefix.
		result.Lines = append(result.Lines, OutputLine{Stream: "stderr", Text: "error[E_CLI_USAGE]: check needs at least one path"})
		for _, line := range strings.Split(usageText, "\n") {
			result.Lines = append(result.Lines, OutputLine{Stream: "stderr", Text: line})
		}
		result.ExitCode = 2
		return result
	}

	files, _ := collectFiles(paths)
	failed := false
	for _, entry := range files {
		validated := validateOne(entry, formatOverride)
		if len(validated.errors) > 0 {
			failed = true
			for _, e := range validated.errors {
				appendErr(e)
			}
			continue
		}
		formatted := formatOne(validated)
		if len(formatted.errors) > 0 {
			failed = true
			for _, e := range formatted.errors {
				appendErr(e)
			}
			continue
		}
		if formatted.formatted != validated.text {
			failed = true
			appendErr(ValidationError{
				File: validated.file, Line: 1, Col: 1, Code: "E_FMT_NOT_CANONICAL",
				Message: "file is not canonically formatted; run fmt --write " + validated.file,
			})
			continue
		}
		appendOut("ok " + validated.file + " (" + validated.format + ")")
	}
	if failed {
		result.ExitCode = 1
	}
	return result
}
