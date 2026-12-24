package logic

import "fmt"

// The live opencode HTTP/SSE adapter lives in its own package and imports this
// package for the shared adapter model. The entry point wires the constructors
// here so this package never imports the adapter implementation; editing the
// adapter therefore only rebuilds the adapter package and the thin command.
type httpAdapterConstructors struct {
	Named        func(baseURL, name, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error)
	WithRawToken func(baseURL, name, rawToken, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error)
}

var newHTTPAdapterConstructors httpAdapterConstructors

// SetHTTPAdapterConstructors installs the HTTP/SSE adapter constructors.
func SetHTTPAdapterConstructors(
	named func(baseURL, name, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error),
	withRawToken func(baseURL, name, rawToken, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error),
) {
	newHTTPAdapterConstructors.Named = named
	newHTTPAdapterConstructors.WithRawToken = withRawToken
}

func newHTTPOpenCodeAdapter(baseURL, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error) {
	return newHTTPOpenCodeAdapterNamed(baseURL, "http-opencode", tokenEnv, workRoot, restoreSessions, reattachDelayMs, importLimit)
}

func newHTTPOpenCodeAdapterNamed(baseURL, name, tokenEnv, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error) {
	if newHTTPAdapterConstructors.Named == nil {
		return nil, fmt.Errorf("opencode HTTP adapter unavailable in this build")
	}
	return newHTTPAdapterConstructors.Named(baseURL, name, tokenEnv, workRoot, restoreSessions, reattachDelayMs, importLimit)
}

func newHTTPOpenCodeAdapterWithRawToken(baseURL, name, rawToken, workRoot string, restoreSessions []string, reattachDelayMs, importLimit int) (OpenCodeAdapter, error) {
	if newHTTPAdapterConstructors.WithRawToken == nil {
		return nil, fmt.Errorf("opencode HTTP adapter unavailable in this build")
	}
	return newHTTPAdapterConstructors.WithRawToken(baseURL, name, rawToken, workRoot, restoreSessions, reattachDelayMs, importLimit)
}

// restoringOpenCodeAdapter is implemented by the HTTP/SSE adapter, which
// replays restored sessions before live SSE and reports completion through the
// settle callback.
type restoringOpenCodeAdapter interface {
	StartRestored(sessions []string, emit func(OpenCodeEvent), settle func(OpenCodeEvent))
}

// redactingOpenCodeAdapter receives container URL/password terms to redact
// from adapter diagnostics and errors.
type redactingOpenCodeAdapter interface {
	AddRedactionTerms(terms []string)
}
