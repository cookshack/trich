package logic

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ocCandidatesOut struct {
	Schema           string        `json:"schema"`
	Command          string        `json:"command"`
	Work             string        `json:"work"`
	Home             string        `json:"home"`
	Candidates       []ocCandidate `json:"candidates"`
	DefaultSelection []string      `json:"defaultSelection"`
}

func ocCandidatesCmd(opts *ocCandidatesOpts) int {
	work, err := ocValidateWork(opts.work, nil)
	if err != nil {
		return ocHandleTopError(err)
	}
	containerOpts := &ocContainerOpts{home: opts.home}
	home, err := ocResolveHomeDir(containerOpts)
	if err != nil {
		return ocHandleTopError(err)
	}
	exists := func(p string) bool {
		_, serr := os.Stat(p)
		return serr == nil
	}
	full, err := ocCandidateList(work, home, exists, opts.added)
	if err != nil {
		return ocHandleTopError(err)
	}
	candidates := make([]ocCandidate, 0, len(full))
	defaultSelection := []string{}
	for _, c := range full {
		candidates = append(candidates, ocCandidate{Path: c.Path, Label: c.Label, Ro: c.Ro, Value: c.Value})
		if c.Value != 0 {
			defaultSelection = append(defaultSelection, c.Path)
		}
	}
	out := ocCandidatesOut{
		Schema: ocSchemaCandidates, Command: "candidates", Work: work, Home: home,
		Candidates: candidates, DefaultSelection: defaultSelection,
	}
	if opts.json {
		ocPrintJSON(out)
	} else {
		lines := []string{}
		for _, c := range candidates {
			lines = append(lines, "candidate "+c.Path+" label="+c.Label+" ro="+
				fmt.Sprintf("%d", c.Ro)+" value="+fmt.Sprintf("%d", c.Value))
		}
		for _, p := range defaultSelection {
			lines = append(lines, "default "+p)
		}
		if len(lines) > 0 {
			fmt.Fprint(ocStdout, strings.Join(lines, "\n")+"\n")
		} else {
			fmt.Fprint(ocStdout, "no candidates\n")
		}
	}
	return 0
}

// ---- prune ----

func ocTryDetectRuntime(kind string) *ocRuntime {
	rt, err := ocDetectRuntime(kind)
	if err != nil {
		return nil
	}
	return &rt
}

func ocRemoveDirTree(dir string) (bool, error) {
	st, err := ocLstatSafe(dir)
	if err != nil {
		return false, ocNewErr("cannot inspect orphan path "+dir+": "+err.Error(), 1)
	}
	if st == nil {
		return false, nil
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return false, ocNewErr("refusing to remove non-directory orphan path: "+dir, 2)
	}
	if uid, ok := ocUID(st); ok && int(uid) != os.Geteuid() {
		return false, ocNewErr("refusing to remove orphan dir not owned by current user: "+dir, 2)
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, ocNewErr("cannot remove orphan dir "+dir+": "+err.Error(), 1)
	}
	return true, nil
}

func ocCleanupStaleBufferMeta(metadataDir string) ([]string, bool, error) {
	cleaned, err := ocCleanStaleMetadataFiles(metadataDir)
	if err != nil {
		return nil, false, err
	}
	removedDir := false
	if entries, rerr := os.ReadDir(metadataDir); rerr == nil && len(entries) == 0 {
		if os.Remove(metadataDir) == nil {
			removedDir = true
		}
	}
	return cleaned, removedDir, nil
}

type ocPruneOut struct {
	Schema      string   `json:"schema"`
	RuntimeDir  string   `json:"runtime_dir"`
	MetadataDir string   `json:"metadata_dir"`
	ContextID   *string  `json:"context_id"`
	Removed     []any    `json:"removed"`
	Skipped     []any    `json:"skipped"`
	Errors      []string `json:"errors"`
}

type ocPruneState struct {
	runtime          string
	rhash            string
	opts             *ocPruneOpts
	out              *ocPruneOut
	processed        map[string]bool
	kept             map[string]bool
	autoRt           *ocRuntime
	listedContainers []string
	hasListed        bool
}

func ocPruneRemoveItem(kind, bufferID, container, path string, cleaned []string, hasCleaned bool) map[string]any {
	m := map[string]any{"kind": kind}
	if bufferID != "" {
		m["buffer_id"] = bufferID
	}
	if container != "" {
		m["container"] = container
	}
	if path != "" {
		m["path"] = path
	}
	if hasCleaned {
		m["cleaned"] = cleaned
	}
	return m
}

func ocPruneOrphanDir(state *ocPruneState, id, metadataDir string) error {
	type match struct {
		info ocInspectInfo
		name string
	}
	matches := []match{}
	if state.autoRt != nil {
		if !state.hasListed {
			state.listedContainers = ocListRuntimeContainers(*state.autoRt, state.rhash)
			state.hasListed = true
		}
		for _, name := range state.listedContainers {
			info, ierr := ocInspectContainer(*state.autoRt, name)
			if ierr != nil {
				return ierr
			}
			if !info.exists {
				continue
			}
			if !info.labelsKnown {
				state.out.Skipped = append(state.out.Skipped, map[string]any{
					"buffer_id": id, "container": name, "reason": "labels_unverifiable",
				})
				return nil
			}
			if info.labels["trich.buffer"] == id {
				matches = append(matches, match{info: info, name: name})
			}
		}
	}
	if len(matches) == 0 && state.opts.contextProvided {
		state.out.Skipped = append(state.out.Skipped, map[string]any{
			"buffer_id": id, "reason": "context_unknown",
		})
		return nil
	}
	for _, m := range matches {
		l := m.info.labels
		owned := l["trich.opencode"] == "1" && l["trich.component"] == "opencode" &&
			l["trich.runtime"] == state.rhash && l["trich.buffer"] == id &&
			l["trich.workspace"] != ""
		if _, ok := l["trich.context"]; !ok {
			owned = false
		}
		if !owned {
			state.out.Skipped = append(state.out.Skipped, map[string]any{
				"buffer_id": id, "container": m.name, "reason": "foreign_or_mismatched_labels",
			})
			return nil
		}
		if state.opts.contextProvided && l["trich.context"] != state.opts.contextID {
			state.out.Skipped = append(state.out.Skipped, map[string]any{
				"buffer_id": id, "container": m.name, "reason": "context_mismatch",
			})
			return nil
		}
		if m.info.running {
			state.out.Skipped = append(state.out.Skipped, map[string]any{
				"buffer_id": id, "container": m.name, "reason": "live_orphan_container",
			})
			return nil
		}
		rm := ocRunRuntime(state.autoRt.path, []string{"rm", "-f", m.name}, 15000, nil)
		if rm.status != 0 {
			after, aerr := ocInspectContainer(*state.autoRt, m.name)
			if aerr != nil {
				return aerr
			}
			if after.exists {
				state.out.Errors = append(state.out.Errors, ocRedact("failed to remove orphan container "+
					m.name+": "+ocRuntimeTail(&rm, 500)))
				return nil
			}
		}
		state.out.Removed = append(state.out.Removed, map[string]any{
			"kind": "container", "buffer_id": id, "container": m.name,
		})
	}
	removed, err := ocRemoveDirTree(metadataDir)
	if err != nil {
		state.out.Errors = append(state.out.Errors, ocRedact(err.Error()))
		return nil
	}
	if removed {
		state.out.Removed = append(state.out.Removed, map[string]any{
			"kind": "dir", "buffer_id": id, "path": metadataDir,
		})
	}
	return nil
}

func ocPruneBufferDir(state *ocPruneState, id, metadataDir string) error {
	runtime := state.runtime
	rhash := state.rhash
	opts := state.opts
	out := state.out
	serverPath := filepath.Join(metadataDir, "server.json")
	if st, _ := ocLstatSafe(serverPath); st == nil {
		return ocPruneOrphanDir(state, id, metadataDir)
	}
	meta, err := ocLoadBufferMeta(metadataDir, runtime, id, true)
	if err != nil {
		out.Errors = append(out.Errors, ocRedact(err.Error()))
		return nil
	}
	if meta == nil {
		return ocPruneOrphanDir(state, id, metadataDir)
	}
	state.processed[meta.container] = true
	if opts.contextProvided && meta.context != opts.contextID {
		out.Skipped = append(out.Skipped, map[string]any{
			"buffer_id": id, "container": meta.container, "reason": "context_mismatch",
		})
		return nil
	}
	if meta.bufferID != id || !ocIsExpectedBufferContainerName(meta.container, runtime, meta.context, meta.bufferID) {
		out.Skipped = append(out.Skipped, map[string]any{
			"buffer_id": id, "container": meta.container, "reason": "metadata_mismatch",
		})
		return nil
	}
	rt, rerr := ocFindRecordedRuntime(meta.runtime)
	if rerr != nil {
		out.Errors = append(out.Errors, ocRedact(rerr.Error()))
		return nil
	}
	info, ierr := ocInspectContainer(rt, meta.container)
	if ierr != nil {
		return ierr
	}
	state.processed[meta.container] = true
	if !info.exists {
		cleaned, removedDir, cerr := ocCleanupStaleBufferMeta(metadataDir)
		if cerr != nil {
			out.Errors = append(out.Errors, ocRedact(cerr.Error()))
			return nil
		}
		out.Removed = append(out.Removed, map[string]any{
			"kind": "metadata", "buffer_id": id, "container": meta.container, "cleaned": cleaned,
		})
		if removedDir {
			out.Removed = append(out.Removed, map[string]any{
				"kind": "dir", "buffer_id": id, "path": metadataDir,
			})
		}
		return nil
	}
	if !info.labelsKnown {
		out.Skipped = append(out.Skipped, map[string]any{
			"buffer_id": id, "container": meta.container, "reason": "labels_unverifiable",
		})
		return nil
	}
	if !ocLabelsOwnedBuffer(info.labels, rhash, meta.context, meta.work, meta.bufferID, meta.workspaceID) {
		out.Skipped = append(out.Skipped, map[string]any{
			"buffer_id": id, "container": meta.container, "reason": "foreign_or_mismatched_labels",
		})
		return nil
	}
	live := false
	if info.running {
		passwordPtr, pwErr := ocReadPassword(metadataDir)
		if pwErr == nil && passwordPtr != nil {
			health := ocCheckHealth(meta.url, *passwordPtr, ocStatusHealthTimeoutMs*1e6, nil, "", "")
			live = health.ok
		}
		if live {
			state.kept[meta.container] = true
			out.Skipped = append(out.Skipped, map[string]any{
				"buffer_id": id, "container": meta.container, "reason": "live",
			})
			return nil
		}
	}
	removedContainer := false
	if info.running {
		stop := ocRunRuntime(rt.path, []string{"stop", "-t", "2", meta.container}, 15000, nil)
		if stop.status != 0 {
			after, aerr := ocInspectContainer(rt, meta.container)
			if aerr != nil {
				return aerr
			}
			if after.exists && after.running {
				out.Errors = append(out.Errors, ocRedact("failed to stop stale container "+meta.container+
					": "+ocRuntimeTail(&stop, 500)))
				return nil
			}
		}
	}
	rm := ocRunRuntime(rt.path, []string{"rm", "-f", meta.container}, 15000, nil)
	if rm.status != 0 {
		after, aerr := ocInspectContainer(rt, meta.container)
		if aerr != nil {
			return aerr
		}
		if after.exists {
			out.Errors = append(out.Errors, ocRedact("failed to remove stale container "+meta.container+
				": "+ocRuntimeTail(&rm, 500)))
			return nil
		}
	} else {
		removedContainer = true
	}
	if removedContainer {
		out.Removed = append(out.Removed, map[string]any{
			"kind": "container", "buffer_id": id, "container": meta.container,
		})
	}
	cleaned, removedDir, cerr := ocCleanupStaleBufferMeta(metadataDir)
	if cerr != nil {
		out.Errors = append(out.Errors, ocRedact(cerr.Error()))
		return nil
	}
	out.Removed = append(out.Removed, map[string]any{
		"kind": "metadata", "buffer_id": id, "container": meta.container, "cleaned": cleaned,
	})
	if removedDir {
		out.Removed = append(out.Removed, map[string]any{
			"kind": "dir", "buffer_id": id, "path": metadataDir,
		})
	}
	return nil
}

func ocEmitPruneOut(out *ocPruneOut, jsonOut bool) {
	if jsonOut {
		ocPrintJSON(out)
		return
	}
	if len(out.Removed) == 0 && len(out.Skipped) == 0 && len(out.Errors) == 0 {
		fmt.Fprint(ocStdout, "nothing to prune runtime-dir="+out.RuntimeDir+"\n")
		return
	}
	for _, raw := range out.Removed {
		item, _ := raw.(map[string]any)
		line := "removed " + fmt.Sprint(item["kind"])
		if v, ok := item["buffer_id"]; ok && v != nil {
			line += " buffer=" + fmt.Sprint(v)
		}
		if v, ok := item["container"]; ok && v != nil {
			line += " container=" + fmt.Sprint(v)
		}
		if v, ok := item["path"]; ok && v != nil {
			line += " path=" + fmt.Sprint(v)
		}
		if arr, ok := item["cleaned"].([]string); ok && len(arr) > 0 {
			line += " cleaned=" + strings.Join(arr, ",")
		}
		fmt.Fprint(ocStdout, ocRedact(line)+"\n")
	}
	for _, raw := range out.Skipped {
		item, _ := raw.(map[string]any)
		buf := ""
		if v, ok := item["buffer_id"]; ok && v != nil {
			buf = fmt.Sprint(v)
		}
		line := "skipped buffer=" + buf
		if v, ok := item["container"]; ok && v != nil {
			line += " container=" + fmt.Sprint(v)
		}
		line += " reason=" + fmt.Sprint(item["reason"])
		fmt.Fprint(ocStdout, ocRedact(line)+"\n")
	}
	for _, err := range out.Errors {
		fmt.Fprint(ocStderr, "trich-opencode: prune error: "+ocRedact(err)+"\n")
	}
}

func ocPruneCmd(opts *ocPruneOpts) int {
	runtime := ocResolveRuntimeArg(opts.runtime)
	out := &ocPruneOut{
		Schema: ocSchemaPrune, RuntimeDir: runtime,
		MetadataDir: filepath.Join(runtime, "opencode"),
		Removed:     []any{}, Skipped: []any{}, Errors: []string{},
	}
	if opts.contextProvided {
		out.ContextID = ocStrPtr(opts.contextID)
	}
	rtSt, err := ocValidateRuntimePath(runtime, false)
	if err != nil {
		return ocHandleTopError(err)
	}
	if rtSt == nil {
		ocEmitPruneOut(out, opts.json)
		return 0
	}
	opencodeDir := filepath.Join(runtime, "opencode")
	if st, _ := ocLstatSafe(opencodeDir); st == nil {
		ocEmitPruneOut(out, opts.json)
		return 0
	}
	if _, err := ocEnsurePrivateDir(opencodeDir, "opencode metadata dir"); err != nil {
		return ocHandleTopError(err)
	}
	buffersDir := filepath.Join(opencodeDir, "buffers")
	if st, _ := ocLstatSafe(buffersDir); st == nil {
		ocEmitPruneOut(out, opts.json)
		return 0
	}
	if _, err := ocEnsurePrivateDir(buffersDir, "buffer metadata root"); err != nil {
		return ocHandleTopError(err)
	}
	rhash := ocRuntimeHash(runtime)
	state := &ocPruneState{
		runtime: runtime, rhash: rhash, opts: opts, out: out,
		processed: map[string]bool{}, kept: map[string]bool{},
		autoRt: ocTryDetectRuntime("auto"),
	}
	ids, lerr := ocListBufferIds(runtime)
	if lerr != nil {
		out.Errors = append(out.Errors, ocRedact(lerr.Error()))
	}
	for _, id := range ids {
		perr := ocPruneBufferDir(state, id, filepath.Join(buffersDir, id))
		if perr != nil {
			out.Errors = append(out.Errors, ocRedact(perr.Error()))
		}
	}
	if state.autoRt != nil {
		if !state.hasListed {
			state.listedContainers = ocListRuntimeContainers(*state.autoRt, rhash)
			state.hasListed = true
		}
		for _, name := range state.listedContainers {
			if state.processed[name] {
				continue
			}
			info, ierr := ocInspectContainer(*state.autoRt, name)
			if ierr != nil {
				out.Errors = append(out.Errors, ocRedact(ierr.Error()))
				continue
			}
			if !info.exists {
				continue
			}
			if !info.labelsKnown {
				out.Skipped = append(out.Skipped, map[string]any{
					"container": name, "reason": "labels_unverifiable",
				})
				continue
			}
			l := info.labels
			owned := l["trich.opencode"] == "1" && l["trich.component"] == "opencode" &&
				l["trich.runtime"] == rhash && l["trich.buffer"] != "" && l["trich.workspace"] != ""
			if !owned {
				out.Skipped = append(out.Skipped, map[string]any{
					"container": name, "reason": "foreign_or_mismatched_labels",
				})
				continue
			}
			if opts.contextProvided && l["trich.context"] != opts.contextID {
				out.Skipped = append(out.Skipped, map[string]any{
					"container": name, "reason": "context_mismatch",
				})
				continue
			}
			if info.running {
				out.Skipped = append(out.Skipped, map[string]any{
					"container": name, "reason": "live_orphan_container",
				})
				continue
			}
			rm := ocRunRuntime(state.autoRt.path, []string{"rm", "-f", name}, 15000, nil)
			if rm.status != 0 {
				after, aerr := ocInspectContainer(*state.autoRt, name)
				if aerr != nil {
					out.Errors = append(out.Errors, ocRedact(aerr.Error()))
					continue
				}
				if after.exists {
					out.Errors = append(out.Errors, ocRedact("failed to remove orphan container "+
						name+": "+ocRuntimeTail(&rm, 500)))
					continue
				}
			}
			out.Removed = append(out.Removed, map[string]any{
				"kind": "container", "container": name, "buffer_id": l["trich.buffer"],
			})
		}
	}
	ocEmitPruneOut(out, opts.json)
	if len(out.Errors) > 0 {
		return 2
	}
	return 0
}

var _ = errors.As
