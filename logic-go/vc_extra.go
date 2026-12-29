package logic

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

/* Extra read-only VC/Git actions matching Electron Bred's VC modes:
 * annotate (blame), branch list, and stash list. Mutating operations stay in
 * host shell-run commands (Bred runs them in shell output views) and GitHub
 * hub/prs lives in github.go. */

var vcAnnotateHeaderRe = regexp.MustCompile(`^([0-9a-f]{39,40})\s+[0-9]+\s+[0-9]+`)

type vcAnnotateCommit struct {
	hash   string
	author string
	date   string
	color  int
}

func vcRunAnnotate(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "annotate", Status: vcStatusOK, TimeoutMs: args.timeoutMs,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	targetAbs, dir, isDir := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	if !args.pathGiven || targetAbs == "" || isDir {
		return vcOutcome{code: "invalid_path", message: "vc annotate needs a file path",
			extra: map[string]any{"no_mutation": true}}
	}
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	rootReal := root
	if rr, err := filepath.EvalSymlinks(root); err == nil {
		rootReal = rr
	}
	resolvedTarget := filepath.Clean(targetAbs)
	if pr, err := filepath.EvalSymlinks(filepath.Dir(targetAbs)); err == nil {
		resolvedTarget = filepath.Join(pr, filepath.Base(targetAbs))
	}
	rel, inRepo := vcTargetInRepo(rootReal, resolvedTarget)
	if !inRepo || rel == "" || rel == "." {
		return vcOutcome{code: "outside_repository", message: "path is outside the repository",
			extra: map[string]any{"no_mutation": true, "repository": true}}
	}
	if fi, err := os.Stat(resolvedTarget); err != nil || fi.IsDir() {
		return vcOutcome{code: "not_found", message: "file not found",
			extra: map[string]any{"no_mutation": true, "repository": true}}
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	res.Path = vcSafePath(rel)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	raw := d.git(root, "annotate", "--line-porcelain", "--", rel)
	if out := vcResultForGitStatus(res, raw.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if raw.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot annotate file",
			extra: map[string]any{"no_mutation": true}}
	}
	commits := make(map[string]*vcAnnotateCommit)
	order := make([]*vcAnnotateCommit, 0, 16)
	curHash := ""
	curAuthor := ""
	curTime := int64(0)
	haveTime := false
	truncated := raw.truncated
	rawText := raw.stdout
	lines := strings.Split(rawText, "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			if curHash == "" {
				continue
			}
			c, ok := commits[curHash]
			if !ok {
				date := ""
				if haveTime {
					date = time.Unix(curTime, 0).Format("2006-01-02")
				}
				c = &vcAnnotateCommit{hash: curHash, author: curAuthor, date: date, color: len(order) % 20}
				commits[curHash] = c
				order = append(order, c)
			}
			if len(res.Lines) >= vcMaxDiffLines {
				truncated = true
				break
			}
			short := c.hash
			if len(short) > 8 {
				short = short[:8]
			}
			author := c.author
			if len(author) > 8 {
				author = author[:8]
			}
			content := vcSanitizeText(line[1:], vcMaxDiffLineBytes)
			text := vcPadRight(vcPadLeft(short, 8), 8) + " " +
				vcPadRight(author, 8) + " " +
				vcPadRight(c.date, 10) + " " + content
			res.Lines = append(res.Lines, text)
			res.LineKinds = append(res.LineKinds, "annotate")
			continue
		}
		if m := vcAnnotateHeaderRe.FindStringSubmatch(line); m != nil {
			curHash = m[1]
			if c, ok := commits[curHash]; ok {
				curAuthor = c.author
				curTime = 0
				haveTime = false
			} else {
				curAuthor = ""
				curTime = 0
				haveTime = false
			}
			continue
		}
		if strings.HasPrefix(line, "author ") {
			curAuthor = vcSanitizeText(strings.TrimPrefix(line, "author "), 80)
			continue
		}
		if strings.HasPrefix(line, "author-time ") {
			if t, ok, _ := parseStrtolExact(strings.TrimSpace(strings.TrimPrefix(line, "author-time "))); ok {
				curTime = t
				haveTime = true
			}
			continue
		}
	}
	res.LineCount = len(res.Lines)
	res.Truncated = truncated
	if truncated && len(res.Lines) > 0 {
		last := len(res.Lines) - 1
		if last >= 0 {
			_ = last
		}
	}
	res.Status = vcStatusOK
	return vcOutcome{result: res}
}

func vcPadRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

func vcPadLeft(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return strings.Repeat(" ", width-len(s)) + s
}

func vcRunBranch(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "branch", Status: vcStatusOK, TimeoutMs: args.timeoutMs,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	_, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	raw := d.git(root, "branch", "--all")
	if out := vcResultForGitStatus(res, raw.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if raw.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot list branches",
			extra: map[string]any{"no_mutation": true}}
	}
	truncated := raw.truncated
	for _, line := range strings.Split(raw.stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(res.Lines) >= vcMaxDiffLines {
			truncated = true
			break
		}
		clean := vcSanitizeText(line, vcMaxDiffLineBytes)
		kind := "branch"
		if strings.HasPrefix(clean, "*") {
			kind = "branch-current"
		} else if strings.Contains(clean, "remotes/") {
			kind = "branch-remote"
		}
		res.Lines = append(res.Lines, clean)
		res.LineKinds = append(res.LineKinds, kind)
	}
	res.LineCount = len(res.Lines)
	res.Truncated = truncated
	res.Status = vcStatusOK
	return vcOutcome{result: res}
}

var vcStashRefLineRe = regexp.MustCompile(`^stash@\{[0-9]{1,4}\}`)

func vcRunStashList(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	timeoutMs int
}, cancel, stop <-chan struct{}) vcOutcome {
	res := vcResult{Action: "stash", Status: vcStatusOK, TimeoutMs: args.timeoutMs,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}}
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	_, dir, _ := vcTargetFromPath(args.workRoot, args.rawPath, args.pathGiven)
	root, out, failed := vcDiscover(dir, d, res.Action, args.timeoutMs)
	if failed {
		return out
	}
	res.Repository = true
	res.Root = vcSafePath(root)
	if out, failed := vcLoadBasics(root, &res, d); failed {
		return out
	}
	raw := d.git(root, "stash", "list")
	if out := vcResultForGitStatus(res, raw.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if raw.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "cannot list stashes",
			extra: map[string]any{"no_mutation": true}}
	}
	truncated := raw.truncated
	for _, line := range strings.Split(raw.stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(res.Lines) >= vcMaxDiffLines {
			truncated = true
			break
		}
		clean := vcSanitizeText(line, vcMaxDiffLineBytes)
		kind := "stash"
		if !vcStashRefLineRe.MatchString(clean) {
			kind = "meta"
		}
		res.Lines = append(res.Lines, clean)
		res.LineKinds = append(res.LineKinds, kind)
	}
	res.LineCount = len(res.Lines)
	res.Truncated = truncated
	res.Status = vcStatusOK
	return vcOutcome{result: res}
}
