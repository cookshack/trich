package launcher

import (
	"os"
	"path/filepath"
	"strings"
)

// defaultSupervisorCandidate returns the repo helper path next to the
// launcher's trich tree (bin/trich-opencode). The Go service
// resolves the same helper from logic-go/.build via its ../../bin sibling.
func defaultSupervisorCandidate(cfg *launcherConfig) string {
	if cfg == nil || cfg.repoRoot == "" {
		return ""
	}
	return filepath.Join(cfg.repoRoot, "bin", "trich-opencode")
}

// verifySupervisorHelper mirrors the service-side safe helper validation:
// no symlinks, regular file, executable, absolute path.
func verifySupervisorHelper(candidate string) (string, string) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", "empty path"
	}
	if strings.ContainsAny(candidate, "\x00\r\n") {
		return "", "invalid path"
	}
	fi, err := lstatOrNil(candidate)
	if err != nil {
		return "", "cannot inspect helper"
	}
	if fi == nil {
		return "", "missing"
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", "refusing symlink helper"
	}
	if !fi.Mode().IsRegular() {
		return "", "not a regular file"
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return "", "not executable"
	}
	return absClean(candidate), ""
}

type supervisorReadiness struct {
	Source    string
	Requested string
	Path      string
	State     string // ok | missing | invalid | unset
	Reason    string
}

func supervisorReadinessFor(cfg *launcherConfig) supervisorReadiness {
	r := supervisorReadiness{Source: "default"}
	def := defaultSupervisorCandidate(cfg)
	r.Requested = def
	if cfg != nil && cfg.service.opencodeSupervisor != nil {
		r.Source = "flag"
		r.Requested = strings.TrimSpace(*cfg.service.opencodeSupervisor)
		if r.Requested == "" {
			r.Requested = *cfg.service.opencodeSupervisor
		}
	} else if cfg != nil {
		if envv := strings.TrimSpace(cfg.env["TRICH_OPENCODE_SUPERVISOR"]); envv != "" {
			r.Source = "env"
			r.Requested = envv
		}
	}
	if strings.TrimSpace(r.Requested) == "" {
		r.State = "unset"
		r.Reason = "missing"
		return r
	}
	path, why := verifySupervisorHelper(r.Requested)
	if why == "" {
		r.State = "ok"
		r.Path = path
		return r
	}
	if why == "missing" {
		r.State = "missing"
	} else {
		r.State = "invalid"
	}
	r.Reason = why
	return r
}

// defaultSupervisorForPass reports the resolved default helper path (only when
// valid) so normal launches record an explicit, reuse-comparable supervisor
// path without overriding explicit flags or TRICH_OPENCODE_SUPERVISOR.
func defaultSupervisorForPass(cfg *launcherConfig) string {
	if cfg == nil || cfg.service.opencodeSupervisor != nil {
		return ""
	}
	if strings.TrimSpace(cfg.env["TRICH_OPENCODE_SUPERVISOR"]) != "" {
		return ""
	}
	r := supervisorReadinessFor(cfg)
	if r.State == "ok" {
		return r.Path
	}
	return ""
}

func supervisorStatusSummary(r supervisorReadiness) map[string]any {
	out := map[string]any{
		"source":  r.Source,
		"status":  r.State,
		"present": r.State == "ok",
	}
	if r.Path != "" {
		out["path"] = r.Path
	}
	if r.State != "ok" && r.Reason != "" {
		out["reason"] = r.Reason
	}
	return out
}
