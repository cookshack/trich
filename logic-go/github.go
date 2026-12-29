package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

/* Electron Bred VC GitHub hub/PRs/review parity. All HTTP happens off the
 * serialized service loop with bounded timeouts/bodies; token/URL/body text
 * are never logged. API base defaults to https://api.github.com and may be
 * overridden for local integration tests with TRICH_GITHUB_API_BASE. */

const (
	ghAPIVersion       = "2026-03-10"
	ghMaxBodyBytes     = 4 << 20
	ghMaxDiffBytes     = 2 << 20
	ghMaxEnrichRows    = 20
	ghMaxTextLines     = 4000
	ghMaxTextLineBytes = 512
)

var (
	ghOwnerRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
	ghThreadIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

type ghState struct {
	mu        sync.Mutex
	prs       map[string]*ghPrInfo
	extraPrs  map[string]*ghPrExtra
	user      string
	notifIDs  []string
	threadIDs []string
}

func newGhState() *ghState {
	return &ghState{prs: map[string]*ghPrInfo{}}
}

type ghPrInfo struct {
	OwnerRepo string
	Number    int
	Branch    string
	State     string
	StateWord string
	Author    string
	Approved  string
	Comments  int
	Full      *ghPR
}

type ghUser struct {
	Login string `json:"login"`
}

type ghRepository struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	HTMLURL  string `json:"html_url"`
}

type ghSubject struct {
	Title            string `json:"title"`
	Type             string `json:"type"`
	URL              string `json:"url"`
	LatestCommentURL string `json:"latest_comment_url"`
}

type ghNotification struct {
	ID         json.RawMessage `json:"id"`
	Reason     string          `json:"reason"`
	UpdatedAt  string          `json:"updated_at"`
	Repository ghRepository    `json:"repository"`
	Subject    ghSubject       `json:"subject"`
}

type ghHead struct {
	Ref string `json:"ref"`
}

type ghPR struct {
	Number         int    `json:"number"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	State          string `json:"state"`
	Merged         bool   `json:"merged"`
	Draft          bool   `json:"draft"`
	ReviewDecision string `json:"review_decision"`
	Head           ghHead `json:"head"`
	User           ghUser `json:"user"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	Comments       int    `json:"comments"`
	Commits        int    `json:"commits"`
	HTMLURL        string `json:"html_url"`
	ReviewComments int    `json:"review_comments"`
}

type ghReview struct {
	Body        string `json:"body"`
	State       string `json:"state"`
	SubmittedAt string `json:"submitted_at"`
	User        ghUser `json:"user"`
}

type ghPRCommit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"commit"`
}

type ghComment struct {
	Body        string `json:"body"`
	CreatedAt   string `json:"created_at"`
	SubmittedAt string `json:"submitted_at"`
	User        ghUser `json:"user"`
}

type ghIssue struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	State     string `json:"state"`
	Comments  int    `json:"comments"`
	HTMLURL   string `json:"html_url"`
	CreatedAt string `json:"created_at"`
	User      ghUser `json:"user"`
}

type ghDiscussion struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	User   ghUser `json:"user"`
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
}

type ghSearchItem struct {
	Number        int    `json:"number"`
	Title         string `json:"title"`
	State         string `json:"state"`
	MergedAt      string `json:"merged_at"`
	UpdatedAt     string `json:"updated_at"`
	HTMLURL       string `json:"html_url"`
	RepositoryURL string `json:"repository_url"`
	Comments      int    `json:"comments"`
	PullRequest   *struct {
		MergedAt string `json:"merged_at"`
	} `json:"pull_request"`
}

type ghSearchResult struct {
	TotalCount int            `json:"total_count"`
	Items      []ghSearchItem `json:"items"`
}

type vcWebRow struct {
	ID         string `json:"id,omitempty"`
	Type       string `json:"type,omitempty"`
	OwnerRepo  string `json:"owner_repo,omitempty"`
	Repo       string `json:"repo,omitempty"`
	Number     int    `json:"number,omitempty"`
	PRNum      int    `json:"pr_num,omitempty"`
	IssueNum   int    `json:"issue_num,omitempty"`
	Tag        string `json:"tag,omitempty"`
	State      string `json:"state,omitempty"`
	PRState    string `json:"pr_state,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Author     string `json:"author,omitempty"`
	ApprovedBy string `json:"approved_by,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Updated    string `json:"updated,omitempty"`
	URL        string `json:"url,omitempty"`
	Comments   int    `json:"comments,omitempty"`
}

func (s *contextService) ghOption(name string) any {
	if s == nil || s.profileConfig == nil {
		return nil
	}
	return s.profileConfig.Options[name]
}

func (s *contextService) ghToken() string {
	v := s.ghOption("core.vc.github.token")
	if str, ok := v.(string); ok {
		return strings.TrimSpace(str)
	}
	return ""
}

func (s *contextService) ghNotificationsAll() bool {
	v := s.ghOption("core.vc.github.notifications.all")
	if b, ok := v.(bool); ok {
		return b
	}
	return true
}

func (s *contextService) ghPrDir(ownerRepo string) string {
	v := s.ghOption("core.vc.github.pr.dirs")
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if str, ok := m[ownerRepo].(string); ok {
		return str
	}
	return ""
}

func ghAPIBase() string {
	base := strings.TrimSpace(os.Getenv("TRICH_GITHUB_API_BASE"))
	if base == "" {
		base = "https://api.github.com"
	}
	return strings.TrimRight(base, "/")
}

type ghHTTPResult struct {
	status  int
	body    []byte
	lastMod string
	code    string
	message string
}

func (s *contextService) ghHTTP(d *vcDeadline, method, path, accept string) ghHTTPResult {
	token := s.ghToken()
	if token == "" {
		return ghHTTPResult{code: "github_token", message: "GitHub token is not set"}
	}
	if d == nil || d.remaining() <= 0 {
		return ghHTTPResult{code: "timed_out", message: "GitHub request timed out"}
	}
	url := ghAPIBase() + path
	ctx, cancel := context.WithTimeout(context.Background(), d.remaining())
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-d.cancel:
			cancel()
		case <-d.stop:
			cancel()
		case <-done:
		}
	}()
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return ghHTTPResult{code: "github_failed", message: "invalid GitHub request"}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", ghAPIVersion)
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return ghHTTPResult{code: "timed_out", message: "GitHub request timed out"}
		}
		select {
		case <-d.cancel:
			return ghHTTPResult{code: "cancelled", message: "GitHub request cancelled"}
		case <-d.stop:
			return ghHTTPResult{status: -1}
		default:
		}
		return ghHTTPResult{code: "github_failed", message: "GitHub request failed"}
	}
	defer resp.Body.Close()
	limit := int64(ghMaxBodyBytes)
	if strings.Contains(accept, "diff") {
		limit = ghMaxDiffBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return ghHTTPResult{code: "github_failed", message: "GitHub read failed"}
	}
	if int64(len(body)) > limit {
		return ghHTTPResult{code: "github_too_large", message: "GitHub response too large"}
	}
	res := ghHTTPResult{status: resp.StatusCode, body: body, lastMod: resp.Header.Get("Last-Modified")}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		switch resp.StatusCode {
		case 401, 403:
			res.code, res.message = "github_auth", "GitHub authentication failed"
		case 404, 410:
			res.code, res.message = "github_not_found", "GitHub resource not found"
		default:
			res.code, res.message = "github_http", fmt.Sprintf("GitHub HTTP %d", resp.StatusCode)
		}
	}
	return res
}

func ghJSON(res ghHTTPResult, out any) (vcOutcome, bool) {
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}, true
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}, true
	}
	if err := json.Unmarshal(res.body, out); err != nil {
		return vcOutcome{code: "github_failed", message: "invalid GitHub response",
			extra: map[string]any{"no_mutation": true}}, true
	}
	return vcOutcome{}, false
}

func ghFormatDate(raw string) string {
	if raw == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		t, err = time.Parse("2006-01-02T15:04:05Z0700", raw)
		if err != nil {
			return ""
		}
	}
	now := time.Now()
	if (t.Year() == now.Year() && t.Month() == now.Month() && t.Day() == now.Day()) ||
		now.Sub(t) < 24*time.Hour && now.Sub(t) >= 0 {
		return fmt.Sprintf("%02dh%02d", t.Hour(), t.Minute()) + strings.Repeat(" ", 15)
	}
	days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	return fmt.Sprintf("%s %04d-%02d-%02d %02dh%02d", days[t.Weekday()],
		t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute())
}

func ghShortReason(reason string) string {
	switch reason {
	case "review_requested":
		return "review"
	case "subscribed":
		return "sub"
	}
	return reason
}

func ghOwnerRepoFromRemote(remote string) string {
	s := strings.TrimSpace(remote)
	s = strings.TrimSuffix(s, ".git")
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.Index(s, ":"); i >= 0 {
		// scp-like git@host:owner/repo (after scheme stripping no port here)
		s = s[i+1:]
	}
	s = strings.Trim(s, "/")
	segs := strings.Split(s, "/")
	if len(segs) >= 2 {
		return segs[len(segs)-2] + "/" + segs[len(segs)-1]
	}
	return ""
}

func ghRepoFromURL(u string) string {
	const prefix = "https://api.github.com/repos/"
	if strings.HasPrefix(u, prefix) {
		return strings.TrimPrefix(u, prefix)
	}
	return ""
}

func ghLastPathNum(u string) int {
	u = strings.TrimRight(u, "/")
	if i := strings.LastIndex(u, "/"); i >= 0 {
		u = u[i+1:]
	}
	n, err := strconv.Atoi(u)
	if err != nil || n < 1 {
		return 0
	}
	return n
}

func ghSanitize(raw string, max int) string {
	return vcSanitizeText(raw, max)
}

func ghStateWord(pr *ghPR) string {
	if pr == nil {
		return "?"
	}
	if pr.Merged {
		return "Merged"
	}
	switch pr.ReviewDecision {
	case "APPROVED":
		return "Approved"
	case "CHANGES_REQUESTED":
		return "Request for changes"
	case "PENDING":
		return "Pending"
	}
	if pr.Draft {
		return "Draft"
	}
	if pr.State != "" {
		return strings.ToUpper(pr.State[:1]) + pr.State[1:]
	}
	return "?"
}

func (s *contextService) ghFetchPr(d *vcDeadline, ownerRepo string, num int, full bool) (*ghPrInfo, vcOutcome, bool) {
	key := ownerRepo + "/" + strconv.Itoa(num)
	if s.gh != nil {
		s.gh.mu.Lock()
		if cached := s.gh.prs[key]; cached != nil && (!full || cached.Full != nil) {
			s.gh.mu.Unlock()
			return cached, vcOutcome{}, false
		}
		s.gh.mu.Unlock()
	}
	res := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/pulls/"+strconv.Itoa(num), "")
	if res.status == 304 {
		return nil, vcOutcome{}, false
	}
	var pr ghPR
	if out, stopped := ghJSON(res, &pr); stopped {
		if out.code == "" && out.stopped {
			return nil, out, true
		}
		return nil, out, true
	}
	var reviews []ghReview
	rr := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/pulls/"+strconv.Itoa(num)+"/reviews", "")
	if rr.code == "" && rr.status < 300 {
		_ = json.Unmarshal(rr.body, &reviews)
	}
	info := &ghPrInfo{
		OwnerRepo: ownerRepo,
		Number:    num,
		Branch:    ghSanitize(pr.Head.Ref, 128),
		State:     ghSanitize(pr.State, 32),
		StateWord: ghStateWord(&pr),
		Author:    "✎" + ghSanitize(pr.User.Login, 64),
		Comments:  len(reviews) + pr.ReviewComments,
		Full:      &pr,
	}
	for _, rv := range reviews {
		if strings.EqualFold(rv.State, "APPROVED") {
			info.Approved = "✔" + ghSanitize(rv.User.Login, 64)
			break
		}
	}
	if full {
		var commits []ghPRCommit
		cr := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/pulls/"+strconv.Itoa(num)+"/commits", "")
		if cr.code == "" && cr.status < 300 {
			_ = json.Unmarshal(cr.body, &commits)
		}
		var comments []ghComment
		cm := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/pulls/"+strconv.Itoa(num)+"/comments", "")
		if cm.code == "" && cm.status < 300 {
			_ = json.Unmarshal(cm.body, &comments)
		}
		// Encode attached data into Full via package-level maps? Keep in a
		// synthetic wrapper below; store in cache extension fields.
		info.Full = &pr
		if s.gh != nil {
			s.gh.mu.Lock()
			s.gh.extraPrs = map[string]*ghPrExtra{}
			s.gh.extraPrs[key] = &ghPrExtra{Reviews: reviews, Commits: commits, Comments: comments}
			s.gh.mu.Unlock()
		}
	} else if s.gh != nil {
		s.gh.mu.Lock()
		if s.gh.extraPrs == nil {
			s.gh.extraPrs = map[string]*ghPrExtra{}
		}
		s.gh.extraPrs[key] = &ghPrExtra{Reviews: reviews}
		s.gh.mu.Unlock()
	}
	if s.gh != nil && !full {
		s.gh.mu.Lock()
		if s.gh.prs[key] == nil || s.gh.prs[key].Full == nil {
			s.gh.prs[key] = info
		}
		s.gh.mu.Unlock()
	}
	return info, vcOutcome{}, false
}

func ghPad(s string, width int, right bool) string {
	if len(s) >= width {
		return s
	}
	pad := strings.Repeat(" ", width-len(s))
	if right {
		return s + pad
	}
	return pad + s
}

func ghHubLine(r vcWebRow, widths []int) string {
	state := ""
	if r.PRState != "" {
		state = r.PRState[:1]
	}
	line := ghPad(state, widths[0], false) + " " +
		ghPad(strconv.Itoa(r.PRNum), widths[1], false) + " " +
		ghPad(r.Repo, widths[2], true) + " " +
		ghPad(r.Reason, widths[3], true) + " " +
		ghPad(r.Subject, widths[4], true) + " " +
		ghPad(r.Updated, widths[5], true) + " " +
		ghPad(r.OwnerRepo, widths[6], false)
	if r.Branch != "" {
		line += " " + r.Branch
	}
	if r.Author != "" {
		line += " " + r.Author
	}
	if r.ApprovedBy != "" {
		line += " " + r.ApprovedBy
	}
	return line
}

func ghPRLine(r vcWebRow, widths []int) string {
	line := ghPad(r.State, widths[0], false) + " " +
		ghPad(strconv.Itoa(r.Number), widths[1], false) + " " +
		ghPad(r.Repo, widths[2], true) + " " +
		ghPad(r.Subject, widths[3], true) + " " +
		ghPad(r.Updated, widths[4], true) + " " +
		ghPad(r.OwnerRepo, widths[5], false)
	if r.Branch != "" {
		line += " " + r.Branch
	}
	if r.Author != "" {
		line += " " + r.Author
	}
	if r.ApprovedBy != "" {
		line += " " + r.ApprovedBy
	}
	if r.Comments > 0 {
		line += " ✉" + strconv.Itoa(r.Comments)
	}
	return line
}

func vcOutcomeText(action, title string, text string) vcOutcome {
	res := vcResult{Action: action, Status: vcStatusOK,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}, WebRows: []vcWebRow{}}
	res.Path = ghSanitize(title, vcMaxPathBytes)
	lines := strings.Split(text, "\n")
	for _, ln := range lines {
		if len(res.Lines) >= ghMaxTextLines {
			res.Truncated = true
			break
		}
		ln = strings.TrimSuffix(ln, "\r")
		res.Lines = append(res.Lines, ghSanitize(ln, ghMaxTextLineBytes))
		res.LineKinds = append(res.LineKinds, "text")
	}
	res.LineCount = len(res.Lines)
	return vcOutcome{result: res}
}

func (s *contextService) vcRunHub(args struct {
	workRoot  string
	rawPath   string
	pathGiven bool
	ownerRepo string
	num       int
	branch    string
	threadID  string
	tag       string
	all       int // -1 option/default, 0 off, 1 on
	timeoutMs int
	action    string
}, cancel, stop <-chan struct{}) vcOutcome {
	d := newVCDeadline(args.timeoutMs, cancel, stop)
	switch args.action {
	case "hub":
		return s.vcHubList(d, args.all)
	case "prs":
		return s.vcPrsList(d)
	case "hub-json":
		return s.vcHubJSON(d, args.all)
	case "prs-json":
		return s.vcPrsJSON(d)
	case "hub-thread-json":
		res := s.ghHTTP(d, "GET", "/notifications/threads/"+args.threadID, "")
		if res.code != "" {
			if res.status == -1 {
				return vcOutcome{stopped: true}
			}
			return vcOutcome{code: res.code, message: res.message,
				extra: map[string]any{"no_mutation": true}}
		}
		var v any
		if err := json.Unmarshal(res.body, &v); err != nil {
			return vcOutcome{code: "github_failed", message: "invalid GitHub response"}
		}
		pretty, _ := json.MarshalIndent(v, "", "  ")
		return vcOutcomeText("text", "vc-hub-"+args.threadID+".json", string(pretty))
	case "hub-pr-json":
		res := s.ghHTTP(d, "GET", "/repos/"+args.ownerRepo+"/pulls/"+strconv.Itoa(args.num), "")
		if res.code != "" {
			if res.status == -1 {
				return vcOutcome{stopped: true}
			}
			return vcOutcome{code: res.code, message: res.message,
				extra: map[string]any{"no_mutation": true}}
		}
		var v any
		if err := json.Unmarshal(res.body, &v); err != nil {
			return vcOutcome{code: "github_failed", message: "invalid GitHub response"}
		}
		pretty, _ := json.MarshalIndent(v, "", "  ")
		return vcOutcomeText("text", "vc-hub-pr-"+strconv.Itoa(args.num)+".json", string(pretty))
	case "pr-show":
		return s.vcPrShow(d, args.ownerRepo, args.num)
	case "pr-diff":
		return s.vcPrDiff(d, args.ownerRepo, args.num)
	case "release-show":
		return s.vcReleaseShow(d, args.ownerRepo, args.tag)
	case "issue-show":
		return s.vcIssueShow(d, args.ownerRepo, args.num)
	case "discussion-show":
		return s.vcDiscussionShow(d, args.ownerRepo, args.num)
	case "hub-mark-read":
		return s.vcHubMark(d, args.threadID, false)
	case "hub-mark-done":
		return s.vcHubMark(d, args.threadID, true)
	case "pr-branch":
		return s.vcPrBranch(d, args.ownerRepo, args.branch)
	case "review-info":
		return s.vcReviewInfo(d, args.workRoot, args.rawPath, args.pathGiven)
	case "review-prepare":
		return s.vcReviewPrepare(d, args.workRoot, args.rawPath, args.pathGiven,
			args.ownerRepo, args.branch, args.num)
	}
	return vcOutcome{code: "invalid_request", message: "unknown GitHub action",
		extra: map[string]any{"no_mutation": true}}
}

func ghAllMode(s *contextService, override int) bool {
	if override == 0 {
		return false
	}
	if override == 1 {
		return true
	}
	return s.ghNotificationsAll()
}

func (s *contextService) vcHubList(d *vcDeadline, allOverride int) vcOutcome {
	path := "/notifications"
	if ghAllMode(s, allOverride) {
		path += "?all=true"
	}
	res := s.ghHTTP(d, "GET", path, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var notifs []ghNotification
	if err := json.Unmarshal(res.body, &notifs); err != nil {
		return vcOutcome{code: "github_failed", message: "invalid GitHub response",
			extra: map[string]any{"no_mutation": true}}
	}
	rows := make([]vcWebRow, 0, len(notifs))
	if len(rows) > 150 {
		rows = rows[:150]
	}
	for _, n := range notifs {
		if len(rows) >= 150 {
			break
		}
		id := strings.Trim(string(n.ID), "\"")
		if id == "" || id == "null" {
			id = ""
		}
		ownerRepo := ghSanitize(n.Repository.FullName, 128)
		repo := ghSanitize(n.Repository.Name, 64)
		if repo == "" && strings.Contains(ownerRepo, "/") {
			parts := strings.SplitN(ownerRepo, "/", 2)
			repo = parts[1]
		}
		typ := ghSanitize(n.Subject.Type, 32)
		subj := ghSanitize(n.Subject.Title, 90)
		if len(subj) > 70 {
			subj = subj[:67] + "..."
		}
		url := ghSanitize(n.Repository.HTMLURL, vcMaxPathBytes)
		row := vcWebRow{ID: id, Type: typ, OwnerRepo: ownerRepo, Repo: repo,
			Subject: subj, Reason: ghShortReason(ghSanitize(n.Reason, 32)),
			Updated: ghFormatDate(n.UpdatedAt), URL: url}
		switch typ {
		case "Release":
			row.Tag = ghSanitize(n.Subject.Title, 128)
			row.URL = url + "/releases/tag/" + row.Tag
		case "PullRequest":
			row.PRNum = ghLastPathNum(n.Subject.URL)
			if row.PRNum == 0 {
				row.PRNum = ghLastPathNum(n.Subject.LatestCommentURL)
			}
			row.Number = row.PRNum
			if row.PRNum > 0 {
				row.URL = url + "/pull/" + strconv.Itoa(row.PRNum)
			}
		case "Issue":
			row.IssueNum = ghLastPathNum(n.Subject.URL)
			if row.IssueNum == 0 {
				row.IssueNum = ghLastPathNum(n.Subject.LatestCommentURL)
			}
			row.Number = row.IssueNum
			if row.IssueNum > 0 {
				row.URL = url + "/issues/" + strconv.Itoa(row.IssueNum)
			}
		case "Discussion":
			row.IssueNum = ghLastPathNum(n.Subject.URL)
			if row.IssueNum == 0 {
				row.IssueNum = ghLastPathNum(n.Subject.LatestCommentURL)
			}
			row.Number = row.IssueNum
			if row.IssueNum > 0 {
				row.URL = url + "/discussions/" + strconv.Itoa(row.IssueNum)
			}
		}
		rows = append(rows, row)
	}
	enriched := 0
	for i := range rows {
		if rows[i].Type == "PullRequest" && rows[i].OwnerRepo != "" &&
			rows[i].PRNum > 0 && enriched < ghMaxEnrichRows {
			enriched++
			info, out, failed := s.ghFetchPr(d, rows[i].OwnerRepo, rows[i].PRNum, false)
			if failed {
				if out.stopped {
					return vcOutcome{stopped: true}
				}
				continue
			}
			if info != nil {
				rows[i].PRState = info.StateWord
				rows[i].Branch = info.Branch
				rows[i].Author = info.Author
				rows[i].ApprovedBy = info.Approved
			}
		}
	}
	widths := []int{1, 4, 0, 0, 0, 16, 0}
	for _, r := range rows {
		if len(r.Repo) > widths[2] {
			widths[2] = len(r.Repo)
		}
		if len(r.Reason) > widths[3] {
			widths[3] = len(r.Reason)
		}
		if len(r.Subject) > widths[4] {
			widths[4] = len(r.Subject)
		}
		if len(r.OwnerRepo) > widths[6] {
			widths[6] = len(r.OwnerRepo)
		}
	}
	resOut := vcResult{Action: "hub", Status: vcStatusOK, TimeoutMs: 0,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}, WebRows: rows}
	resOut.RowCount = len(rows)
	if len(rows) == 0 {
		resOut.Lines = []string{"No notifications"}
		resOut.LineKinds = []string{"meta"}
	}
	for _, r := range rows {
		resOut.Lines = append(resOut.Lines, ghSanitize(ghHubLine(r, widths), ghMaxTextLineBytes))
		resOut.LineKinds = append(resOut.LineKinds, "hub")
	}
	resOut.LineCount = len(resOut.Lines)
	return vcOutcome{result: resOut}
}

func (s *contextService) ghCurrentUser(d *vcDeadline) (string, vcOutcome, bool) {
	if s.gh != nil {
		s.gh.mu.Lock()
		u := s.gh.user
		s.gh.mu.Unlock()
		if u != "" {
			return u, vcOutcome{}, false
		}
	}
	res := s.ghHTTP(d, "GET", "/user", "")
	if res.code != "" {
		if res.status == -1 {
			return "", vcOutcome{stopped: true}, true
		}
		return "", vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}, true
	}
	var u ghUser
	if out, stopped := ghJSON(res, &u); stopped {
		return "", out, true
	}
	if s.gh != nil {
		s.gh.mu.Lock()
		s.gh.user = ghSanitize(u.Login, 64)
		s.gh.mu.Unlock()
	}
	return u.Login, vcOutcome{}, false
}

func (s *contextService) vcPrsList(d *vcDeadline) vcOutcome {
	user, out, failed := s.ghCurrentUser(d)
	if failed {
		return out
	}
	path := "/search/issues?q=is:pr+author:" + user +
		"+sort:updated-desc&per_page=50"
	res := s.ghHTTP(d, "GET", path, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var sr ghSearchResult
	if out, stopped := ghJSON(res, &sr); stopped {
		return out
	}
	rows := make([]vcWebRow, 0, len(sr.Items))
	for _, it := range sr.Items {
		ownerRepo := ghRepoFromURL(it.RepositoryURL)
		if ownerRepo == "" {
			continue
		}
		repo := ownerRepo
		if i := strings.Index(ownerRepo, "/"); i >= 0 {
			repo = ownerRepo[i+1:]
		}
		state := "C"
		if it.State == "open" {
			state = "O"
		} else if it.MergedAt != "" || (it.PullRequest != nil && it.PullRequest.MergedAt != "") {
			state = "M"
		}
		row := vcWebRow{Type: "PullRequest", OwnerRepo: ghSanitize(ownerRepo, 128),
			Repo: ghSanitize(repo, 64), Number: it.Number, PRNum: it.Number,
			State: state, Subject: ghSanitize(it.Title, 160),
			Updated:  ghFormatDate(it.UpdatedAt),
			URL:      ghSanitize(it.HTMLURL, vcMaxPathBytes),
			Comments: it.Comments}
		rows = append(rows, row)
	}
	for i := range rows {
		if i >= ghMaxEnrichRows {
			break
		}
		info, out, failed := s.ghFetchPr(d, rows[i].OwnerRepo, rows[i].Number, false)
		if failed {
			if out.stopped {
				return vcOutcome{stopped: true}
			}
			continue
		}
		if info != nil {
			rows[i].PRState = info.StateWord
			rows[i].Branch = info.Branch
			rows[i].Author = info.Author
			rows[i].ApprovedBy = info.Approved
			rows[i].Comments = info.Comments
		}
	}
	widths := []int{1, 4, 0, 0, 0, 0}
	for _, r := range rows {
		if len(r.Repo) > widths[2] {
			widths[2] = len(r.Repo)
		}
		if len(r.Subject) > widths[3] {
			widths[3] = len(r.Subject)
		}
		if len(r.Updated) > widths[4] {
			widths[4] = len(r.Updated)
		}
		if len(r.OwnerRepo) > widths[5] {
			widths[5] = len(r.OwnerRepo)
		}
	}
	resOut := vcResult{Action: "prs", Status: vcStatusOK,
		Lines: []string{}, LineKinds: []string{}, Hunks: []vcHunk{},
		Files: []vcFile{}, Commits: []vcCommit{}, WebRows: rows}
	resOut.RowCount = len(rows)
	if len(rows) == 0 {
		resOut.Lines = []string{"Empty"}
		resOut.LineKinds = []string{"meta"}
	}
	for _, r := range rows {
		resOut.Lines = append(resOut.Lines, ghSanitize(ghPRLine(r, widths), ghMaxTextLineBytes))
		resOut.LineKinds = append(resOut.LineKinds, "pr")
	}
	resOut.LineCount = len(resOut.Lines)
	return vcOutcome{result: resOut}
}

func (s *contextService) vcHubJSON(d *vcDeadline, allOverride int) vcOutcome {
	path := "/notifications"
	if ghAllMode(s, allOverride) {
		path += "?all=true"
	}
	res := s.ghHTTP(d, "GET", path, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var v any
	if err := json.Unmarshal(res.body, &v); err != nil {
		return vcOutcome{code: "github_failed", message: "invalid GitHub response"}
	}
	pretty, _ := json.MarshalIndent(v, "", "  ")
	return vcOutcomeText("text", "vc-hub.json", string(pretty))
}

func (s *contextService) vcPrsJSON(d *vcDeadline) vcOutcome {
	user, out, failed := s.ghCurrentUser(d)
	if failed {
		return out
	}
	path := "/search/issues?q=is:pr+author:" + user +
		"+sort:updated-desc&per_page=50"
	res := s.ghHTTP(d, "GET", path, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var v any
	if err := json.Unmarshal(res.body, &v); err != nil {
		return vcOutcome{code: "github_failed", message: "invalid GitHub response"}
	}
	pretty, _ := json.MarshalIndent(v, "", "  ")
	return vcOutcomeText("text", "vc-prs.json", string(pretty))
}

func (s *contextService) ghPrExtraGet(ownerRepo string, num int) *ghPrExtra {
	if s.gh == nil {
		return nil
	}
	key := ownerRepo + "/" + strconv.Itoa(num)
	s.gh.mu.Lock()
	defer s.gh.mu.Unlock()
	if s.gh.extraPrs == nil {
		return nil
	}
	if ex := s.gh.extraPrs[key]; ex != nil {
		return ex
	}
	return nil
}

type ghPrExtra struct {
	Reviews  []ghReview
	Commits  []ghPRCommit
	Comments []ghComment
}

func (s *contextService) vcPrShow(d *vcDeadline, ownerRepo string, num int) vcOutcome {
	info, out, failed := s.ghFetchPr(d, ownerRepo, num, true)
	if failed {
		return out
	}
	if info == nil || info.Full == nil {
		return vcOutcome{code: "github_not_found", message: "PR not found"}
	}
	pr := info.Full
	var ex *ghPrExtra
	if s.gh != nil {
		key := ownerRepo + "/" + strconv.Itoa(num)
		s.gh.mu.Lock()
		ex = s.gh.extraPrs[key]
		s.gh.mu.Unlock()
	}
	title := pr.Title
	if title == "" {
		title = "PR " + strconv.Itoa(num)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Branch* %s\n", info.Branch)
	fmt.Fprintf(&b, "*State*  %s (%s)\n", info.StateWord, ghSanitize(pr.State, 32))
	fmt.Fprintf(&b, "*Created* %s\n", ghFormatDate(pr.CreatedAt))
	fmt.Fprintf(&b, "*By* %s\n\n", ghSanitize(pr.User.Login, 64))
	fmt.Fprintf(&b, "# %s\n\n", ghSanitize(title, 200))
	fmt.Fprintf(&b, "%s\n", strings.TrimSpace(pr.Body))
	if ex != nil && len(ex.Commits) > 0 {
		fmt.Fprintf(&b, "\n## Commits (%d)\n\n", len(ex.Commits))
		for _, c := range ex.Commits {
			sha := c.SHA
			if len(sha) > 7 {
				sha = sha[:7]
			}
			msg := c.Commit.Message
			if i := strings.IndexByte(msg, '\n'); i >= 0 {
				msg = msg[:i]
			}
			fmt.Fprintf(&b, "- %s %s\n", sha, ghSanitize(msg, 200))
		}
	}
	if ex != nil && len(ex.Comments) > 0 {
		fmt.Fprintf(&b, "\n## Comments (%d)\n\n", len(ex.Comments))
		for _, c := range ex.Comments {
			fmt.Fprintf(&b, "**%s** %s\n\n%s\n", ghSanitize(c.User.Login, 64),
				ghFormatDate(c.CreatedAt), strings.TrimSpace(c.Body))
		}
	}
	if ex != nil && len(ex.Reviews) > 0 {
		fmt.Fprintf(&b, "\n## Reviews\n")
		for _, r := range ex.Reviews {
			fmt.Fprintf(&b, "\n**%s** %s %s\n", ghSanitize(r.User.Login, 64),
				ghSanitize(r.State, 32), ghFormatDate(r.SubmittedAt))
			if strings.TrimSpace(r.Body) != "" {
				fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(r.Body))
			}
		}
	}
	return vcOutcomeText("text", "PR "+strconv.Itoa(num), b.String())
}

func (s *contextService) vcPrDiff(d *vcDeadline, ownerRepo string, num int) vcOutcome {
	res := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/pulls/"+strconv.Itoa(num),
		"application/vnd.github.diff")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	out := vcResult{Action: "diff", Status: vcStatusOK, Scope: "pr",
		Path: "PR " + strconv.Itoa(num), Lines: []string{}, LineKinds: []string{},
		Hunks: []vcHunk{}, Files: []vcFile{}, Commits: []vcCommit{},
		WebRows: []vcWebRow{}}
	b := newVCTreeBuilder(nil, "")
	raw := string(res.body)
	trunc := len(res.body) > ghMaxDiffBytes
	if len(raw) > vcMaxTreeOutputBytes {
		raw = raw[:vcMaxTreeOutputBytes]
		trunc = true
	}
	if trunc {
		b.truncated = true
	}
	b.appendRaw(raw, trunc)
	b.finish(&out, b.truncated)
	out.Action = "diff"
	out.Scope = "pr"
	out.Path = "PR " + strconv.Itoa(num)
	out.Status = vcStatusOK
	return vcOutcome{result: out}
}

func (s *contextService) vcReleaseShow(d *vcDeadline, ownerRepo, tag string) vcOutcome {
	res := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/releases/tags/"+tag, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var rel ghRelease
	if out, stopped := ghJSON(res, &rel); stopped {
		return out
	}
	text := "# " + tag + "\n\n" + strings.TrimSpace(rel.Body) + "\n"
	return vcOutcomeText("text", "Release "+tag, text)
}

func (s *contextService) vcIssueShow(d *vcDeadline, ownerRepo string, num int) vcOutcome {
	res := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/issues/"+strconv.Itoa(num), "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var issue ghIssue
	if out, stopped := ghJSON(res, &issue); stopped {
		return out
	}
	var comments []ghComment
	cr := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/issues/"+strconv.Itoa(num)+"/comments", "")
	if cr.code == "" && cr.status < 300 {
		_ = json.Unmarshal(cr.body, &comments)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", ghSanitize(issue.Title, 200))
	fmt.Fprintf(&b, "%s\n", strings.TrimSpace(issue.Body))
	if len(comments) > 0 {
		fmt.Fprintf(&b, "\n## Comments (%d)\n\n", issue.Comments)
		for _, c := range comments {
			fmt.Fprintf(&b, "**%s** %s\n\n%s\n\n", ghSanitize(c.User.Login, 64),
				ghFormatDate(c.CreatedAt), strings.TrimSpace(c.Body))
		}
	}
	return vcOutcomeText("text", "Issue-"+strconv.Itoa(num), b.String())
}

func (s *contextService) vcDiscussionShow(d *vcDeadline, ownerRepo string, num int) vcOutcome {
	res := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/discussions/"+strconv.Itoa(num), "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": true}}
	}
	var disc ghDiscussion
	if out, stopped := ghJSON(res, &disc); stopped {
		return out
	}
	var comments []ghComment
	cr := s.ghHTTP(d, "GET", "/repos/"+ownerRepo+"/discussions/"+strconv.Itoa(num)+"/comments", "")
	if cr.code == "" && cr.status < 300 {
		_ = json.Unmarshal(cr.body, &comments)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", ghSanitize(disc.Title, 200))
	fmt.Fprintf(&b, "%s\n", strings.TrimSpace(disc.Body))
	if len(comments) > 0 {
		fmt.Fprintf(&b, "\n## Comments (%d)\n\n", len(comments))
		for _, c := range comments {
			fmt.Fprintf(&b, "**%s** %s\n\n%s\n\n", ghSanitize(c.User.Login, 64),
				ghFormatDate(c.CreatedAt), strings.TrimSpace(c.Body))
		}
	}
	return vcOutcomeText("text", "Discussion-"+strconv.Itoa(num), b.String())
}

func (s *contextService) vcHubMark(d *vcDeadline, threadID string, done bool) vcOutcome {
	method := "PATCH"
	msg := "Marked as read"
	if done {
		method = "DELETE"
		msg = "Marked as done"
	}
	res := s.ghHTTP(d, method, "/notifications/threads/"+threadID, "")
	if res.code != "" {
		if res.status == -1 {
			return vcOutcome{stopped: true}
		}
		return vcOutcome{code: res.code, message: res.message,
			extra: map[string]any{"no_mutation": false}}
	}
	return vcOutcomeText("text", "notifications", msg)
}

func (s *contextService) vcPrBranch(d *vcDeadline, ownerRepo, branch string) vcOutcome {
	dir := s.ghPrDir(ownerRepo)
	if dir == "" {
		return vcOutcome{code: "vc_need_dir",
			message: "Need a dir in core.vc.github.pr.dirs for " + ownerRepo,
			extra:   map[string]any{"no_mutation": true}}
	}
	if !pathAttemptOK(dir) {
		return vcOutcome{code: "invalid_path", message: "invalid PR directory",
			extra: map[string]any{"no_mutation": true}}
	}
	cur := d.git(dir, "branch", "--show-current")
	if out := vcResultForGitStatus(vcResult{}, cur.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if cur.exitCode != 0 {
		return vcOutcome{code: "not_repository", message: "not a git repository",
			extra: map[string]any{"no_mutation": true}}
	}
	current := strings.TrimSpace(strings.TrimSuffix(cur.stdout, "\n"))
	if current == branch {
		return vcOutcomeText("text", "branch switch", "Already in "+branch+"\n")
	}
	st := d.git(dir, "status", "--porcelain")
	if out := vcResultForGitStatus(vcResult{}, st.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if st.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "git status failed",
			extra: map[string]any{"no_mutation": true}}
	}
	if strings.TrimSpace(st.stdout) != "" {
		return vcOutcome{code: "vc_dirty",
			message: "Changes in " + current + ". Commit or stash first",
			extra:   map[string]any{"no_mutation": true}}
	}
	fetch := d.git(dir, "fetch", "origin", branch+":"+branch)
	if out := vcResultForGitStatus(vcResult{}, fetch.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if fetch.exitCode != 0 {
		return vcOutcome{code: "vc_fetch_failed", message: "fetch failed",
			extra: map[string]any{"no_mutation": true}}
	}
	co := d.git(dir, "checkout", branch)
	if out := vcResultForGitStatus(vcResult{}, co.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if co.exitCode != 0 {
		return vcOutcome{code: "vc_checkout_failed", message: "checkout failed",
			extra: map[string]any{"no_mutation": true}}
	}
	return vcOutcomeText("text", "branch switch", "Now in "+branch+"\n")
}

func (s *contextService) vcReviewInfo(d *vcDeadline, workRoot, rawPath string, pathGiven bool) vcOutcome {
	// Discover repository from the active target path/current directory.
	_, dir, _ := vcTargetFromPath(workRoot, rawPath, pathGiven)
	gitRoot, out, failed := vcDiscover(dir, d, "review-info", vcDefaultTimeoutMs)
	if failed {
		return out
	}
	br := d.git(gitRoot, "branch", "--show-current")
	if out := vcResultForGitStatus(vcResult{}, br.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if br.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "Error getting current branch"}
	}
	branch := strings.TrimSpace(strings.TrimSuffix(br.stdout, "\n"))
	rem := d.git(gitRoot, "config", "--get", "remote.origin.url")
	if out := vcResultForGitStatus(vcResult{}, rem.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if rem.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "Error getting git remote"}
	}
	remote := strings.TrimSpace(strings.TrimSuffix(rem.stdout, "\n"))
	ownerRepo := ghOwnerRepoFromRemote(remote)
	if ownerRepo == "" || !ghOwnerRepoRe.MatchString(ownerRepo) {
		return vcOutcome{code: "vc_failed", message: "Failed to parse owner/repo from remote"}
	}
	prNum := 0
	if s.gh != nil {
		s.gh.mu.Lock()
		for _, info := range s.gh.prs {
			if info != nil && info.OwnerRepo == ownerRepo && info.Branch == branch {
				prNum = info.Number
				break
			}
		}
		s.gh.mu.Unlock()
	}
	res := vcResult{Action: "review-info", Status: vcStatusOK, Branch: ghSanitize(branch, 128),
		Path: ghSanitize(ownerRepo, 128), Lines: []string{}, LineKinds: []string{},
		Hunks: []vcHunk{}, Files: []vcFile{}, Commits: []vcCommit{},
		WebRows: []vcWebRow{}}
	if prNum > 0 {
		res.Commit = strconv.Itoa(prNum)
	}
	return vcOutcome{result: res}
}

func (s *contextService) vcReviewPrepare(d *vcDeadline, workRoot, rawPath string,
	pathGiven bool, ownerRepo, branch string, num int) vcOutcome {
	if !ghOwnerRepoRe.MatchString(ownerRepo) || num < 1 || branch == "" {
		return vcOutcome{code: "invalid_request", message: "invalid review parameters",
			extra: map[string]any{"no_mutation": true}}
	}
	info, out, failed := s.ghFetchPr(d, ownerRepo, num, true)
	if failed {
		return out
	}
	if info == nil || info.Branch != branch {
		actual := ""
		if info != nil && info.Branch != "" {
			actual = " (vs PR " + info.Branch + ")"
		}
		return vcOutcomeText("text", "review",
			"Branch "+branch+actual+"\n")
	}
	_, dir, _ := vcTargetFromPath(workRoot, rawPath, pathGiven)
	gitRoot, out, failed := vcDiscover(dir, d, "review-prepare", vcDefaultTimeoutMs)
	if failed {
		return out
	}
	fetch := d.git(gitRoot, "fetch", "origin")
	if out := vcResultForGitStatus(vcResult{}, fetch.status); out.code != "" || out.stopped || out.result.Status != "" {
		return out
	}
	if fetch.exitCode != 0 {
		return vcOutcome{code: "vc_fetch_failed", message: "Failed to fetch origin"}
	}
	sym := d.git(gitRoot, "symbolic-ref", "refs/remotes/origin/HEAD")
	if sym.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "Failed to get default branch"}
	}
	def := strings.TrimSpace(strings.TrimSuffix(sym.stdout, "\n"))
	def = strings.TrimPrefix(def, "refs/remotes/origin/")
	if def == "" {
		return vcOutcome{code: "vc_failed", message: "Failed to get default branch"}
	}
	lm := d.git(gitRoot, "rev-parse", def)
	if lm.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "Local " + def + " missing"}
	}
	rm := d.git(gitRoot, "rev-parse", "origin/"+def)
	if rm.exitCode != 0 {
		return vcOutcome{code: "vc_failed", message: "Missing origin/" + def}
	}
	if strings.TrimSpace(lm.stdout) != strings.TrimSpace(rm.stdout) {
		upd := d.git(gitRoot, "fetch", "origin", def+":"+def)
		if upd.exitCode != 0 {
			return vcOutcome{code: "vc_fetch_failed", message: "fetch failed"}
		}
	}
	prompt := "Please review https://github.com/" + ownerRepo + "/pull/" +
		strconv.Itoa(num) + ". The PR is on branch " + branch +
		", which I've already checked out in the current directory. Focus on reviewing the changes, I will do the CI checks."
	return vcOutcomeText("review", "review", prompt)
}
