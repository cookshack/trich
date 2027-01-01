package logic

// Keep the folded-index transform and eligibility constants build-independent:
// regex candidate extraction in workspace_search.go uses the same transform
// (and CGO_ENABLED=0 builds still compile the scanner/matcher path).
const workspaceFTSMaxRuneFallback = 3

// foldWorkspaceFTSContent lowercases ASCII bytes only. Non-ASCII UTF-8 bytes
// are preserved byte-for-byte, so the transform is a character-wise
// homomorphism over valid UTF-8: if original content contains the original
// query, folded content contains the folded query. Case-insensitive literal
// queries are only fast-pathed when the query is pure ASCII; files containing
// any non-ASCII byte have fts_ci_ok=0 and are always candidates so Unicode
// simple-fold quirks (e.g. K/Kelvin sign, s/long s) stay fully authoritative
// in the matcher. Invalid UTF-8 is never indexed and is likewise always a
// candidate.
func foldWorkspaceFTSContent(b []byte) []byte {
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return b
}

func foldWorkspaceFTSString(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func workspaceFTSASCIIOnly(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

func workspaceFTSASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
