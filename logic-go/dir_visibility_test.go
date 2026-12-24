package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func visReq(t *testing.T, svc *contextService, ioc *revealCaptureIO, fields map[string]any) map[string]any {
	t.Helper()
	req := map[string]any{"v": 1, "id": "req", "source": "agent", "actor": "visibility-test"}
	for k, v := range fields {
		req[k] = v
	}
	if req["op"] == "open-dir" && req["base"] == nil {
		// Legacy visibility fixtures use workspace-relative paths; per-buffer
		// current-dir defaults are covered by dedicated current-dir tests.
		req["base"] = "workspace"
	}
	line, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	svc.handleLine(string(line))
	return ioc.lastResponse(t)
}

func visListingField(t *testing.T, r map[string]any, viewID string) map[string]any {
	t.Helper()
	view, _ := r["view"].(map[string]any)
	if view == nil {
		t.Fatalf("response missing view: %v", r)
	}
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v == nil || v["id"] != viewID {
			continue
		}
		listing, _ := v["listing"].(map[string]any)
		if listing == nil {
			t.Fatalf("view %s missing listing: %v", viewID, v)
		}
		return listing
	}
	t.Fatalf("view %s missing from response", viewID)
	return nil
}

func visListingNames(listing map[string]any) string {
	entries, _ := listing["entries"].([]any)
	names := make([]string, 0, len(entries))
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil {
			names = append(names, e["name"].(string))
		}
	}
	return strings.Join(names, ",")
}

func visListingHas(listing map[string]any, name string) bool {
	entries, _ := listing["entries"].([]any)
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil && e["name"] == name {
			return true
		}
	}
	return false
}

func visEntry(t *testing.T, listing map[string]any, name string) map[string]any {
	t.Helper()
	entries, _ := listing["entries"].([]any)
	for _, raw := range entries {
		e, _ := raw.(map[string]any)
		if e != nil && e["name"] == name {
			return e
		}
	}
	t.Fatalf("entry %q missing from %s", name, visListingNames(listing))
	return nil
}

func visRowNames(r map[string]any, viewID string) []string {
	view, _ := r["view"].(map[string]any)
	views, _ := view["views"].([]any)
	for _, raw := range views {
		v, _ := raw.(map[string]any)
		if v == nil || v["id"] != viewID {
			continue
		}
		rows, _ := v["rows"].([]any)
		names := make([]string, 0, len(rows))
		for _, rr := range rows {
			row, _ := rr.(map[string]any)
			cells, _ := row["cells"].([]any)
			if len(cells) > 0 {
				cell, _ := cells[0].(map[string]any)
				names = append(names, cell["text"].(string))
			}
		}
		return names
	}
	return nil
}

func visMarks(listing map[string]any) []string {
	arr, _ := listing["marks"].([]any)
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func writeVisibilityWork(t *testing.T, work string) {
	t.Helper()
	dirs := []string{"sub", ".hdir", "hdir~"}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(work, d), 0755); err != nil {
			t.Fatal(err)
		}
	}
	files := []struct {
		name string
		text string
	}{
		{"visible.txt", "visible\n"},
		{"alpha.txt", "alpha\n"},
		{".hidden", "HIDDEN_SECRET_CONTENT\n"},
		{"backup~", "BACKUP_SECRET_CONTENT\n"},
		{".both~", "BOTH_SECRET_CONTENT\n"},
		{"sub/child.txt", "child\n"},
		{"sub/.subhidden", "sub hidden\n"},
		{"sub/backup2~", "sub backup\n"},
		{".hdir/secret.txt", "hidden dir\n"},
		{"hdir~/inside.txt", "backup dir\n"},
	}
	base := time.Unix(1700000000, 0)
	for i, f := range files {
		p := filepath.Join(work, filepath.FromSlash(f.name))
		if err := os.WriteFile(p, []byte(f.text), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, base.Add(time.Duration(i)*time.Second),
			base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDirVisibilityDefaultsTogglesSortFilterAndRows(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeVisibilityWork(t, work)
	svc, ioc := newRevealTestService(t, work)

	r := visReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID, _ := r["view_id"].(string)
	listing := visListingField(t, r, dirID)
	if listing["show_hidden"] != false || listing["show_backups"] != false {
		t.Fatalf("default visibility flags mismatch: %v", listing)
	}
	if got := visListingNames(listing); got != "sub,alpha.txt,visible.txt" {
		t.Fatalf("default visible entries = %q, want sub,alpha.txt,visible.txt", got)
	}
	for _, name := range []string{".hidden", "backup~", ".both~", ".hdir", "hdir~"} {
		if visListingHas(listing, name) {
			t.Fatalf("default listing exposed filtered entry %q", name)
		}
	}
	rowNames := visRowNames(r, dirID)
	if strings.Join(rowNames, ",") != "sub,alpha.txt,visible.txt" {
		t.Fatalf("default display rows = %v", rowNames)
	}
	e := visEntry(t, listing, "alpha.txt")
	if e["hidden"] != false || e["backup"] != false {
		t.Fatalf("visible entry flags mismatch: %v", e)
	}

	// Toggle show-hidden: dotfiles appear, backups remain hidden (including a
	// dot-backup), and entry flags are additive.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-hidden"})
	if r["ok"] != true || r["show_hidden"] != true || r["show_backups"] != false {
		t.Fatalf("show-hidden toggle failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if listing["show_hidden"] != true || listing["show_backups"] != false {
		t.Fatalf("show-hidden listing flags mismatch: %v", listing)
	}
	if visListingHas(listing, "backup~") || visListingHas(listing, ".both~") {
		t.Fatalf("show-hidden exposed backup names: %s", visListingNames(listing))
	}
	if visListingHas(listing, ".hidden") == false || visListingHas(listing, ".hdir") == false {
		t.Fatalf("show-hidden missing dot entries: %s", visListingNames(listing))
	}
	e = visEntry(t, listing, ".hidden")
	if e["hidden"] != true || e["backup"] != false {
		t.Fatalf(".hidden flags mismatch: %v", e)
	}
	e = visEntry(t, listing, ".hdir")
	if e["kind"] != "dir" || e["hidden"] != true {
		t.Fatalf(".hdir entry mismatch: %v", e)
	}

	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-backups"})
	if r["ok"] != true || r["show_hidden"] != true || r["show_backups"] != true {
		t.Fatalf("show-backups toggle failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	for _, name := range []string{"backup~", ".both~", "hdir~"} {
		if visListingHas(listing, name) == false {
			t.Fatalf("show-backups missing %q: %s", name, visListingNames(listing))
		}
	}
	e = visEntry(t, listing, "backup~")
	if e["backup"] != true || e["hidden"] != false {
		t.Fatalf("backup entry flags mismatch: %v", e)
	}
	e = visEntry(t, listing, ".both~")
	if e["hidden"] != true || e["backup"] != true {
		t.Fatalf(".both~ flags mismatch: %v", e)
	}
	// Rows and listing entries stay in lockstep, dirs first.
	rowNames = visRowNames(r, dirID)
	if len(rowNames) != 8 {
		t.Fatalf("all-visible rows = %v, want 8 entries", rowNames)
	}
	if rowNames[0] != ".hdir" && rowNames[0] != "hdir~" && rowNames[0] != "sub" {
		t.Fatalf("first row not a directory: %v", rowNames)
	}

	// Explicit flags on show-hidden/show-backups set rather than toggle.
	r = visReq(t, svc, ioc, map[string]any{
		"op": "dir", "view": dirID, "action": "show-hidden",
		"show_hidden": false, "show_backups": true,
	})
	if r["ok"] != true || r["show_hidden"] != false || r["show_backups"] != true {
		t.Fatalf("explicit set flags failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if visListingHas(listing, ".hidden") || visListingHas(listing, ".both~") ||
		visListingHas(listing, "backup~") == false {
		t.Fatalf("explicit hidden false/backups true mismatch: %s", visListingNames(listing))
	}

	// Generic show_hidden/show_backups booleans on another action (refresh).
	r = visReq(t, svc, ioc, map[string]any{
		"op": "dir", "view": dirID, "action": "refresh",
		"show_hidden": true, "show_backups": false,
	})
	if r["ok"] != true {
		t.Fatalf("refresh with flags failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if listing["show_hidden"] != true || listing["show_backups"] != false ||
		visListingHas(listing, ".hidden") == false || visListingHas(listing, "backup~") {
		t.Fatalf("refresh with flags mismatch: %s", visListingNames(listing))
	}

	// Filter applies after visibility: hidden match present only when shown.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "filter", "value": "hidden"})
	listing = visListingField(t, r, dirID)
	if r["ok"] != true || visListingNames(listing) != ".hidden" {
		t.Fatalf("filter hidden mismatch: %s", visListingNames(listing))
	}
	r = visReq(t, svc, ioc, map[string]any{
		"op": "dir", "view": dirID, "action": "show-hidden", "show_hidden": false,
	})
	listing = visListingField(t, r, dirID)
	if len(visListingNames(listing)) != 0 {
		t.Fatalf("hidden filter leaked while hidden off: %s", visListingNames(listing))
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "filter", "value": ""})
	if r["ok"] != true {
		t.Fatalf("filter clear failed: %v", r)
	}
	// Sort is applied to the visible set; name-asc includes hidden when shown.
	r = visReq(t, svc, ioc, map[string]any{
		"op": "dir", "view": dirID, "action": "sort", "value": "name-asc",
		"show_hidden": true, "show_backups": true,
	})
	listing = visListingField(t, r, dirID)
	names := strings.Split(visListingNames(listing), ",")
	if len(names) != 8 || names[0] != ".both~" && names[0] != ".hdir" {
		// Dirs always sort first; verify exact dirs-first name ordering.
		want := ".hdir,hdir~,sub,.both~,.hidden,alpha.txt,backup~,visible.txt"
		if visListingNames(listing) != want {
			t.Fatalf("name-asc visible ordering = %s, want %s", visListingNames(listing), want)
		}
	}
	// Listings are entry-only: no synthetic parent row under visibility toggles.
	r = visReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "sub"})
	if r["ok"] != true {
		t.Fatalf("open-dir sub failed: %v", r)
	}
	subID, _ := r["view_id"].(string)
	rows := visRowNames(r, subID)
	if len(rows) == 0 || rows[0] == ".." {
		t.Fatalf("sub default rows should contain no parent row: %v", rows)
	}
	for _, req := range []map[string]any{
		{"op": "dir", "view": subID, "action": "show-hidden"},
		{"op": "dir", "view": subID, "action": "show-backups"},
	} {
		r = visReq(t, svc, ioc, req)
		if r["ok"] != true {
			t.Fatalf("sub toggle failed: %v", r)
		}
		rows = visRowNames(r, subID)
		for _, name := range rows {
			if name == ".." {
				t.Fatalf("parent row appeared after visibility toggle: %v", rows)
			}
		}
	}
	// Select a hidden row, then hide hidden: cursor clamps and selection never
	// points at a filtered entry.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": subID, "action": "sort", "value": "name-asc"})
	rows = visRowNames(r, subID)
	hiddenIdx := -1
	for i, name := range rows {
		if name == ".subhidden" {
			hiddenIdx = i
		}
	}
	if hiddenIdx < 0 {
		t.Fatalf(".subhidden row missing: %v", rows)
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": subID, "action": "select", "index": hiddenIdx})
	if r["ok"] != true {
		t.Fatalf("select hidden row failed: %v", r)
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": subID, "action": "show-hidden", "show_hidden": false})
	listing = visListingField(t, r, subID)
	sel, _ := listing["selection"].(map[string]any)
	rows = visRowNames(r, subID)
	cursor, _ := listing["cursor"].(float64)
	if int(cursor) < 0 || int(cursor) >= len(rows) ||
		visListingHas(listing, ".subhidden") || (sel != nil && sel["path"] == ".subhidden") {
		t.Fatalf("hide did not clamp selection safely: listing=%v rows=%v", listing, rows)
	}
}

func TestDirVisibilityMarksRevealAndRestore(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeVisibilityWork(t, work)
	restorePath := filepath.Join(t.TempDir(), "restore.json")
	svc, ioc := newRestoreAuditService(t, work, "command", "ctx-dir-vis-restore", restorePath, nil)
	svc.authToken = "DIR_VISIBILITY_TOKEN_SECRET"

	r := visReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "."})
	dirID := r["view_id"].(string)
	// Show hidden, mark hidden and visible entries, then hide hidden.
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-hidden"}); r["ok"] != true {
		t.Fatalf("show hidden failed: %v", r)
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "mark", "path": ".hidden"}); r["ok"] != true {
		t.Fatalf("mark hidden failed: %v", r)
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "mark", "path": "visible.txt"}); r["ok"] != true {
		t.Fatalf("mark visible failed: %v", r)
	}
	marks, _ := r["marks"].([]any)
	if len(marks) != 2 || marks[0] != ".hidden" || marks[1] != "visible.txt" {
		t.Fatalf("marks while shown = %v", r["marks"])
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-hidden", "show_hidden": false})
	listing := visListingField(t, r, dirID)
	if got := visMarks(listing); len(got) != 1 || got[0] != "visible.txt" {
		t.Fatalf("hidden mark leaked while hidden off: %v", got)
	}
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil || len(rec.Dir.Marks) != 2 {
		t.Fatalf("stored marks lost hidden entry: %+v", rec.Dir)
	}
	// Mark explicitly hidden while hidden off: accepted but omitted from the
	// filtered response/listing until hidden is shown.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "mark", "path": "backup~"})
	if r["ok"] != true {
		t.Fatalf("mark backup while hidden failed: %v", r)
	}
	if got, _ := r["marks"].([]any); len(got) != 1 || got[0] != "visible.txt" {
		t.Fatalf("filtered mark response leaked backup mark: %v", r["marks"])
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-backups"}); r["ok"] != true {
		t.Fatalf("show backups failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if got := visMarks(listing); strings.Join(got, ",") != "backup~,visible.txt" {
		t.Fatalf("visible marks after backup shown = %v", got)
	}

	// Reveal hidden file: filtered out while hidden off, selected while shown.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "reveal", "path": ".hidden"})
	if r["ok"] != true {
		t.Fatalf("reveal hidden while hidden off failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if sel, _ := listing["selection"].(map[string]any); sel != nil && sel["path"] == ".hidden" {
		t.Fatalf("reveal selected filtered hidden entry: %v", sel)
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-hidden"}); r["ok"] != true {
		t.Fatalf("show hidden again failed: %v", r)
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "reveal", "path": ".hidden"}); r["ok"] != true {
		t.Fatalf("reveal hidden while shown failed: %v", r)
	}
	listing = visListingField(t, r, dirID)
	if sel, _ := listing["selection"].(map[string]any); sel == nil || sel["path"] != ".hidden" {
		t.Fatalf("reveal shown hidden entry selection = %v", sel)
	}

	// open-dir reveal respects request visibility flags and validation.
	r = visReq(t, svc, ioc, map[string]any{
		"op": "open-dir", "path": "sub", "reveal": "sub/.subhidden",
		"show_hidden": false,
	})
	if r["ok"] != true {
		t.Fatalf("open-dir reveal hidden off failed: %v", r)
	}
	subID := r["view_id"].(string)
	if sel, _ := visListingField(t, r, subID)["selection"].(map[string]any); sel != nil && sel["path"] == "sub/.subhidden" {
		t.Fatalf("open-dir reveal selected hidden off entry: %v", sel)
	}
	r = visReq(t, svc, ioc, map[string]any{
		"op": "open-dir", "path": "sub", "reveal": "sub/.subhidden",
		"show_hidden": true,
	})
	if r["ok"] != true {
		t.Fatalf("open-dir reveal hidden on failed: %v", r)
	}
	if sel, _ := visListingField(t, r, subID)["selection"].(map[string]any); sel == nil || sel["path"] != "sub/.subhidden" {
		t.Fatalf("open-dir reveal hidden on selection = %v", sel)
	}

	// Restore roundtrip preserves flags, entries visibility, marks and
	// selection; the restore file never contains workspace paths or token.
	r = visReq(t, svc, ioc, map[string]any{"op": "focus", "view": dirID})
	if r["ok"] != true {
		t.Fatalf("focus dir failed: %v", r)
	}
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "reveal", "path": ".hidden"}); r["ok"] != true {
		t.Fatalf("reveal hidden before save failed: %v", r)
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("restore-save failed: %v", r)
	}
	data, err := os.ReadFile(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, secret := range []string{work, "DIR_VISIBILITY_TOKEN_SECRET", "HIDDEN_SECRET_CONTENT", "BACKUP_SECRET_CONTENT"} {
		if strings.Contains(text, secret) {
			t.Fatalf("restore file leaked %q", secret)
		}
	}
	var saved restoreFile
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	var savedListing *restoreListing
	for _, rv := range saved.Views {
		if rv.Kind == viewKindListing && rv.Listing != nil && rv.Listing.Path == "." {
			savedListing = rv.Listing
		}
	}
	if savedListing == nil || savedListing.ShowHidden == false || savedListing.ShowBackups == false ||
		strings.Join(savedListing.Marks, ",") != ".hidden,backup~,visible.txt" {
		t.Fatalf("saved listing visibility/marks mismatch: %+v", savedListing)
	}
	restored, rio := newRestoreAuditService(t, work, "command", "ctx-dir-vis-restore", "", nil)
	if _, err := restored.loadRestoreIfExists(restorePath); err != nil {
		t.Fatalf("restore load failed: %v", err)
	}
	rec = restored.vm.byID[dirID]
	if rec == nil || rec.Dir == nil || rec.Dir.ShowHidden == false || rec.Dir.ShowBackups == false {
		t.Fatalf("restored visibility flags mismatch: %+v", rec)
	}
	r = visReq(t, restored, rio, map[string]any{"id": "v", "op": "view"})
	listing = visListingField(t, r, dirID)
	if listing["show_hidden"] != true || listing["show_backups"] != true ||
		visListingHas(listing, ".hidden") == false || visListingHas(listing, "backup~") == false {
		t.Fatalf("restored listing visibility mismatch: %v", listing)
	}
	if got := visMarks(listing); strings.Join(got, ",") != ".hidden,backup~,visible.txt" {
		t.Fatalf("restored marks mismatch: %v", got)
	}
	if sel, _ := listing["selection"].(map[string]any); sel == nil || sel["path"] != ".hidden" {
		t.Fatalf("restored selection mismatch: %v", sel)
	}

	// Default false restore (legacy/absent flags) hides entries and restores
	// with flags false; invalid boolean/unknown types are rejected without
	// echoing the bad value and leave a target service untouched.
	defWork := t.TempDir()
	writeVisibilityWork(t, defWork)
	defPath := filepath.Join(t.TempDir(), "def-restore.json")
	defSvc, defIO := newRestoreAuditService(t, defWork, "command", "ctx-dir-vis-default", defPath, nil)
	r = visReq(t, defSvc, defIO, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("default open-dir failed: %v", r)
	}
	r = visReq(t, defSvc, defIO, map[string]any{"op": "restore-save"})
	if r["ok"] != true {
		t.Fatalf("default restore-save failed: %v", r)
	}
	defData, err := os.ReadFile(defPath)
	if err != nil {
		t.Fatal(err)
	}
	var defSaved restoreFile
	if err := json.Unmarshal(defData, &defSaved); err != nil {
		t.Fatal(err)
	}
	for _, rv := range defSaved.Views {
		if rv.Kind == viewKindListing && rv.Listing != nil &&
			(rv.Listing.ShowHidden || rv.Listing.ShowBackups) {
			t.Fatalf("default restore saved visibility true: %+v", rv.Listing)
		}
	}
	defRestored, defRIO := newRestoreAuditService(t, defWork, "command", "ctx-dir-vis-default", "", nil)
	if err := defRestored.loadRestoreBytes(defData); err != nil {
		t.Fatalf("default restore load failed: %v", err)
	}
	r = visReq(t, defRestored, defRIO, map[string]any{"id": "v", "op": "view"})
	listing = nil
	for _, raw := range r["view"].(map[string]any)["views"].([]any) {
		v := raw.(map[string]any)
		if l, ok := v["listing"].(map[string]any); ok && l["path"] == "." {
			listing = l
		}
	}
	if listing == nil {
		t.Fatalf("default restored listing missing: %v", r)
	}
	if listing["show_hidden"] != false || listing["show_backups"] != false ||
		visListingHas(listing, ".hidden") || visListingHas(listing, "backup~") {
		t.Fatalf("default restored listing exposed filtered entries: %v", listing)
	}

	var rawMap map[string]any
	if err := json.Unmarshal(data, &rawMap); err != nil {
		t.Fatal(err)
	}
	badBool := strings.Replace(string(data),
		`"show_hidden": true`, `"show_hidden": "VIS_SECRET_BAD_BOOL"`, 1)
	if badBool == string(data) {
		badBool = strings.Replace(string(data),
			`"show_hidden":true`, `"show_hidden":"VIS_SECRET_BAD_BOOL"`, 1)
	}
	dst, _ := newRestoreAuditService(t, work, "command", "ctx-dir-vis-restore", "", nil)
	beforeViews := len(dst.vm.views)
	if err := dst.loadRestoreBytes([]byte(badBool)); err == nil {
		t.Fatal("restore accepted non-boolean show_hidden")
	} else if strings.Contains(err.Error(), "VIS_SECRET_BAD_BOOL") {
		t.Fatalf("restore validation error echoed bad value: %v", err)
	}
	if len(dst.vm.views) != beforeViews {
		t.Fatalf("failed restore mutated target service")
	}
	badUnknown := strings.Replace(string(data),
		`"show_hidden": true`, `"show_hidden": true, "show_secret": true`, 1)
	if badUnknown == string(data) {
		badUnknown = strings.Replace(string(data),
			`"show_hidden":true`, `"show_hidden":true,"show_secret":true`, 1)
	}
	if err := dst.loadRestoreBytes([]byte(badUnknown)); err == nil {
		t.Fatal("restore accepted unknown visibility field")
	}
}

func TestDirVisibilityWatcherFlagsMarksAndSelection(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeVisibilityWork(t, work)
	svc, ioc := newRevealTestService(t, work)
	r := visReq(t, svc, ioc, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	rec := svc.vm.byDirPath["."]
	if rec == nil || rec.Dir == nil {
		t.Fatal("missing listing rec")
	}
	apply := func() bool {
		st := svc.dirWatchWorker.ensureViewState(rec.ID, rec.Dir.Path, rec.Dir.watchGen)
		full, complete := computeDirWatchFullScanFilterEx(work, rec.Dir.Path, nil, nil,
			rec.Dir.ShowHidden, rec.Dir.ShowBackups)
		if complete == false {
			t.Fatal("full scan incomplete")
		}
		imm := computeDirWatchImmediateFilterEx(work, rec.Dir.Path, nil, nil,
			rec.Dir.ShowHidden, rec.Dir.ShowBackups)
		res := dirWatchResult{
			job: dirWatchJob{
				workRoot: work, recID: rec.ID, path: rec.Dir.Path,
				gen: rec.Dir.watchGen, wantRoot: rec.Dir.watchSig == "",
				showHidden: rec.Dir.ShowHidden, showBackups: rec.Dir.ShowBackups,
			},
			sig: full.sig, topHashes: full.topHashes, entries: full.entries,
			imm: imm, rootEntries: imm.entries, rootOK: true,
			started: time.Now(), duration: time.Millisecond,
		}
		changed := svc.applyDirWatchFullResult(rec, st, res)
		svc.dirWatchScheduleAfterFull(st, res)
		return changed
	}
	if apply() {
		t.Fatal("baseline scan reported change")
	}
	rev := rec.Dir.Revision
	// Hidden/backup changes are ignored while filtered out.
	for _, name := range []string{".watched-hidden", "watched-backup~", ".watched-dir"} {
		path := filepath.Join(work, name)
		if name == ".watched-dir" {
			if err := os.MkdirAll(filepath.Join(path, "nested"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "nested", "f.txt"), []byte("x\n"), 0644); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte("x\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if apply() {
			t.Fatalf("filtered %s change triggered watcher event", name)
		}
		if rec.Dir.Revision != rev {
			t.Fatalf("filtered %s change bumped revision", name)
		}
	}
	// A visible change still triggers and updates visible listing.
	if err := os.WriteFile(filepath.Join(work, "watch-visible.txt"), []byte("v\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if apply() == false {
		t.Fatal("visible change not detected")
	}
	if rec.Dir.Revision <= rev {
		t.Fatal("visible change did not bump revision")
	}
	rev = rec.Dir.Revision
	// Toggle show-hidden through the service: re-read includes previously
	// filtered names and watcher baseline switches to hidden-visible scans.
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-hidden"})
	if r["ok"] != true {
		t.Fatalf("show-hidden failed: %v", r)
	}
	listing := visListingField(t, r, dirID)
	if visListingHas(listing, ".watched-hidden") == false || visListingHas(listing, ".watched-dir") == false {
		t.Fatalf("toggle did not refresh filtered entries: %s", visListingNames(listing))
	}
	if apply() {
		t.Fatal("post-toggle baseline reported change")
	}
	rev = rec.Dir.Revision
	// Mark a hidden file, then delete it through watcher refresh: stale mark is
	// pruned and flags/selection are preserved.
	if r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "mark", "path": ".watched-hidden"}); r["ok"] != true {
		t.Fatalf("mark watched hidden failed: %v", r)
	}
	rev = rec.Dir.Revision
	if err := os.WriteFile(filepath.Join(work, ".watched-hidden"), []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if apply() == false {
		t.Fatal("hidden change ignored while show_hidden true")
	}
	if rec.Dir.Revision <= rev || rec.Dir.ShowHidden == false {
		t.Fatalf("hidden watcher refresh state mismatch: rev=%d want>%d hidden=%v",
			rec.Dir.Revision, rev, rec.Dir.ShowHidden)
	}
	if dirMarksEqual(rec.Dir.Marks, []string{".watched-hidden"}) == false {
		t.Fatalf("mark not preserved through watcher refresh: %v", rec.Dir.Marks)
	}
	rev = rec.Dir.Revision
	if err := os.Remove(filepath.Join(work, ".watched-hidden")); err != nil {
		t.Fatal(err)
	}
	if apply() == false {
		t.Fatal("hidden delete not detected while show_hidden true")
	}
	if len(rec.Dir.Marks) != 0 {
		t.Fatalf("stale hidden mark not pruned: %v", rec.Dir.Marks)
	}
	rev = rec.Dir.Revision
	// Backup changes remain ignored until show-backups is enabled.
	if err := os.WriteFile(filepath.Join(work, "watched-backup~"), []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if apply() {
		t.Fatal("backup change emitted while show_backups false")
	}
	if rec.Dir.Revision != rev {
		t.Fatal("backup change bumped revision while hidden")
	}
	r = visReq(t, svc, ioc, map[string]any{"op": "dir", "view": dirID, "action": "show-backups"})
	if r["ok"] != true {
		t.Fatalf("show-backups failed: %v", r)
	}
	if apply() {
		t.Fatal("post-backups baseline reported change")
	}
	if err := os.WriteFile(filepath.Join(work, "watched-backup~"), []byte("changed2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if apply() == false {
		t.Fatal("backup change ignored while show_backups true")
	}
}

func TestDirVisibilityRoleStaleNoMutationNoTokenLeak(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	writeVisibilityWork(t, work)
	token := "DIR_VISIBILITY_ROLE_TOKEN_7f41"
	ioc := &revealCaptureIO{}
	ro := newContextService(sliceNew(work), ioc, "ctx-dir-vis-ro", "read-only", 8)
	ro.authToken = token
	ro.handleLine(`{"v":1,"id":"hello","op":"hello","protocol":"trich-context","protocol_version":1,"role":"read-only","token":"` + token + `"}`)
	if r := ioc.lastResponse(t); r["ok"] != true {
		t.Fatalf("ro hello failed: %v", r)
	}
	seq0 := ro.seq
	for _, req := range []map[string]any{
		{"op": "open-dir", "path": ".", "show_hidden": true},
		{"op": "dir", "action": "show-hidden"},
		{"op": "dir", "action": "show-backups", "show_backups": true},
	} {
		r := visReq(t, ro, ioc, req)
		if r["ok"] != false || r["code"] != "capability_denied" {
			t.Fatalf("read-only %v response = %v", req["op"], r)
		}
		if ro.seq != seq0 {
			t.Fatalf("read-only %v bumped seq", req["op"])
		}
	}
	if len(ro.vm.views) != 0 {
		t.Fatalf("read-only created listings: %d", len(ro.vm.views))
	}

	edit, eio := newRevealTestService(t, work)
	edit.authToken = token
	beforeViews := len(edit.vm.views)
	for _, req := range []map[string]any{
		{"op": "open-dir", "path": ".", "show_hidden": "yes"},
		{"op": "open-dir", "path": ".", "show_backups": 1},
	} {
		r := visReq(t, edit, eio, req)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("invalid open-dir flags accepted: %v", r)
		}
	}
	if len(edit.vm.views) != beforeViews || edit.seq != 0 {
		t.Fatalf("invalid open-dir mutated service: views=%d seq=%d", len(edit.vm.views), edit.seq)
	}
	r := visReq(t, edit, eio, map[string]any{"op": "open-dir", "path": "."})
	if r["ok"] != true {
		t.Fatalf("edit open-dir failed: %v", r)
	}
	dirID := r["view_id"].(string)
	rec := edit.vm.byDirPath["."]
	baseSeq := edit.seq
	baseRev := rec.Dir.Revision
	baseEvents := eio.eventCount()
	// Invalid flag types and values: structured errors with no mutation/seq/event.
	for _, req := range []map[string]any{
		{"op": "dir", "view": dirID, "action": "show-hidden", "show_hidden": "VIS_BAD_VALUE"},
		{"op": "dir", "view": dirID, "action": "show-backups", "show_backups": 3},
		{"op": "dir", "view": dirID, "action": "refresh", "show_hidden": nil, "show_backups": "no"},
	} {
		r = visReq(t, edit, eio, req)
		if r["ok"] != false || r["code"] != "invalid_request" {
			t.Fatalf("invalid dir flags response = %v", r)
		}
		if edit.seq != baseSeq || rec.Dir.Revision != baseRev ||
			rec.Dir.ShowHidden || rec.Dir.ShowBackups || eio.eventCount() != baseEvents {
			t.Fatalf("invalid dir flags mutated state: seq=%d rev=%d hidden=%v backups=%v events=%d",
				edit.seq, rec.Dir.Revision, rec.Dir.ShowHidden, rec.Dir.ShowBackups, eio.eventCount())
		}
	}
	// Stale base_seq rejects show-hidden without changing flags/seq/revision.
	r = visReq(t, edit, eio, map[string]any{
		"op": "dir", "view": dirID, "action": "show-hidden", "base_seq": baseSeq - 1,
	})
	if r["ok"] != false || r["code"] != "conflict" || edit.seq != baseSeq ||
		rec.Dir.ShowHidden || rec.Dir.Revision != baseRev || eio.eventCount() != baseEvents {
		t.Fatalf("stale show-hidden mismatch: %v", r)
	}
	// Successful action bumps seq once, changes flags/revision and publishes one event.
	r = visReq(t, edit, eio, map[string]any{
		"op": "dir", "view": dirID, "action": "show-hidden", "base_seq": baseSeq,
	})
	if r["ok"] != true || edit.seq != baseSeq+1 || rec.Dir.ShowHidden == false ||
		rec.Dir.Revision <= baseRev {
		t.Fatalf("show-hidden success mismatch: %v seq=%d rev=%d",
			r, edit.seq, rec.Dir.Revision)
	}
	// Responses/events never contain token, hidden/backup file contents, or
	// the rejected bad flag value.
	rawResp, _ := json.Marshal(eio.responses)
	rawEv, _ := json.Marshal(eio.events)
	rawRo, _ := json.Marshal(ioc.responses)
	all := string(rawResp) + string(rawEv) + string(rawRo)
	for _, secret := range []string{
		token, "HIDDEN_SECRET_CONTENT", "BACKUP_SECRET_CONTENT", "BOTH_SECRET_CONTENT",
		"VIS_BAD_VALUE",
	} {
		if strings.Contains(all, secret) {
			t.Fatalf("dir visibility response/event leaked %q", secret)
		}
	}
}
