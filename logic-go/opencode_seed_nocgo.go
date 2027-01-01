//go:build !cgo

package logic

// openCodeSeedPlanForView requires the cgo libsqlite3 readonly reader.
// CGO_ENABLED=0 builds keep compiling and fall back to current HTTP-only
// reattach behavior.
func (s *contextService) openCodeSeedPlanForView(ext *externalViewState) (openCodeSeedPlan, bool) {
	return openCodeSeedPlan{}, false
}
