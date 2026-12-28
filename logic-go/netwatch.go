package logic

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Host network identity watch. Bred's main-net.mjs does the same: containers
// bake /etc/resolv.conf when Docker starts them, so after suspend/resume or a
// Wi-Fi/VPN switch an old Code container keeps asking the old network's DNS.
// A changed fingerprint marks container-backed Code views stale; the next
// prompt (or code-interrupt) restarts the container with the current resolver.
const defaultNetworkWatchInterval = 2 * time.Second

var containerNetInterfaceRe = regexp.MustCompile(`^(?:docker|br-|veth|virbr|podman|cni|flannel|kube|vxlan)`)

func hostNetworkFingerprint() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	v4 := []string{}
	v6 := []string{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 ||
			containerNetInterfaceRe.MatchString(iface.Name) {
			continue
		}
		addrs, aerr := iface.Addrs()
		if aerr != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				v4 = append(v4, iface.Name+":"+ip4.String())
			} else if ip.To16() != nil {
				v6 = append(v6, iface.Name+":"+ip.String())
			}
		}
	}
	if len(v4) == 0 {
		v4 = v6
	}
	sort.Strings(v4)
	return v4
}

func fingerprintsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func cloneFingerprint(fp []string) []string {
	if len(fp) == 0 {
		return nil
	}
	return append([]string(nil), fp...)
}

type networkState struct {
	Schema      string   `json:"schema"`
	Fingerprint []string `json:"fingerprint"`
}

func (s *contextService) networkStatePath() string {
	if s == nil || strings.TrimSpace(s.runtimeDir) == "" {
		return ""
	}
	return filepath.Join(s.runtimeDir, "network-state.json")
}

func (s *contextService) loadNetworkFingerprint() ([]string, bool) {
	path := s.networkStatePath()
	if path == "" {
		return nil, false
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 64*1024 {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var st networkState
	if json.Unmarshal(data, &st) != nil || st.Schema != "trich-network-state/v1" {
		return nil, false
	}
	for _, item := range st.Fingerprint {
		if len(item) > 256 || strings.ContainsAny(item, "\r\n\x00") {
			return nil, false
		}
	}
	return cloneFingerprint(st.Fingerprint), true
}

func (s *contextService) saveNetworkFingerprint(fp []string) {
	path := s.networkStatePath()
	if path == "" {
		return
	}
	if fi, err := os.Lstat(path); err == nil {
		if !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
			return
		}
	} else if !os.IsNotExist(err) {
		return
	}
	data, err := json.Marshal(networkState{Schema: "trich-network-state/v1", Fingerprint: cloneFingerprint(fp)})
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return
	}
	if _, werr := f.Write(append(data, '\n')); werr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

func (s *contextService) networkFingerprintKey() string {
	return strings.Join(s.netFingerprint, "\n")
}

// startNetworkWatch starts the host network-identity poller. The initial
// baseline is loaded from the runtime state file so a network change while the
// service was stopped still marks existing containers stale on startup.
func (s *contextService) startNetworkWatch() {
	if s == nil || s.netWatchStarted {
		return
	}
	s.netWatchStarted = true
	if s.netFingerprintFn == nil {
		s.netFingerprintFn = hostNetworkFingerprint
	}
	if saved, ok := s.loadNetworkFingerprint(); ok {
		s.netFingerprint = saved
		s.netFingerprintSet = true
	}
	interval := s.netWatchInterval
	if interval <= 0 {
		interval = defaultNetworkWatchInterval
	}
	fn := s.netFingerprintFn
	go func() {
		send := func(fp []string) bool {
			select {
			case s.netEvents <- fp:
				return true
			case <-s.stopCh:
				return false
			}
		}
		if !send(fn()) {
			return
		}
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-t.C:
				if !send(fn()) {
					return
				}
			}
		}
	}()
}

// handleNetworkChanged runs on the service loop with a fresh fingerprint. The
// first fingerprint without saved state is only a baseline; a real change
// marks every live container-backed Code view stale and publishes a snapshot.
func (s *contextService) handleNetworkChanged(fp []string) {
	if s == nil {
		return
	}
	if !s.netFingerprintSet {
		s.netFingerprint = cloneFingerprint(fp)
		s.netFingerprintSet = true
		s.saveNetworkFingerprint(s.netFingerprint)
		// First run with no saved baseline (upgrade/fresh state): existing
		// restored containers may predate the current network, so mark them
		// stale once; new containers clear it when they finish starting.
		changed := false
		stale := 0
		for _, e := range s.containers {
			if s.markContainerNetStale(e) {
				changed = true
				stale++
			}
		}
		if changed {
			fmt.Fprintf(os.Stderr, "trich-slice: info network_change action=mark_stale_init stale_buffers=%d\n", stale)
			s.seq++
			snap := s.makeSnapshot(&auditMeta{Source: "container", Actor: "network"})
			s.publish(snap)
		}
		return
	}
	if fingerprintsEqual(s.netFingerprint, fp) {
		return
	}
	s.netFingerprint = cloneFingerprint(fp)
	s.saveNetworkFingerprint(s.netFingerprint)
	changed := false
	stale := 0
	for _, e := range s.containers {
		if s.markContainerNetStale(e) {
			changed = true
			stale++
		}
	}
	if !changed {
		return
	}
	fmt.Fprintf(os.Stderr, "trich-slice: info network_change action=mark_stale stale_buffers=%d\n", stale)
	s.seq++
	snap := s.makeSnapshot(&auditMeta{Source: "container", Actor: "network"})
	s.publish(snap)
}

func (s *contextService) markContainerNetStale(e *containerBuffer) bool {
	if s == nil || e == nil || e.closed {
		return false
	}
	changed := false
	if !e.NetStale {
		e.NetStale = true
		changed = true
	}
	seen := map[string]bool{}
	for _, vid := range append([]string{e.ViewID}, e.ViewIDs...) {
		if vid == "" || seen[vid] {
			continue
		}
		seen[vid] = true
		rec := s.vm.byID[vid]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		if !rec.External.NetStale {
			rec.External.NetStale = true
			rec.External.invalidateRenderCache()
			changed = true
		}
	}
	return changed
}

func (s *contextService) clearContainerNetStale(e *containerBuffer) bool {
	if s == nil || e == nil {
		return false
	}
	e.NetStale = false
	e.NetFingerprint = s.networkFingerprintKey()
	changed := false
	seen := map[string]bool{}
	for _, vid := range append([]string{e.ViewID}, e.ViewIDs...) {
		if vid == "" || seen[vid] {
			continue
		}
		seen[vid] = true
		rec := s.vm.byID[vid]
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		if rec.External.NetStale {
			rec.External.NetStale = false
			rec.External.invalidateRenderCache()
			changed = true
		}
	}
	return changed
}
