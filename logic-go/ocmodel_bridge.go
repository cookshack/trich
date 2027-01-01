package logic

import (
	ocmodel "trich/internal/ocmodel"
)

// The shared opencode adapter model lives in internal/ocmodel so the HTTP/SSE
// adapter implementation can use it without importing this service package.
// Aliases and thin wrappers keep the service's internal names stable.
type AdapterAgentInfo = ocmodel.AdapterAgentInfo
type AdapterProviderInfo = ocmodel.AdapterProviderInfo
type AdapterModelInfo = ocmodel.AdapterModelInfo
type AdapterModelRef = ocmodel.AdapterModelRef
type OpenCodeEvent = ocmodel.OpenCodeEvent
type AdapterResult = ocmodel.AdapterResult
type AdapterSessionInfo = ocmodel.AdapterSessionInfo
type OpenCodeAdapter = ocmodel.OpenCodeAdapter

const MaxCodeSessionList = ocmodel.MaxCodeSessionList
const MaxOpenCodeAgents = ocmodel.MaxOpenCodeAgents
const MaxOpenCodeModels = ocmodel.MaxOpenCodeModels
const MaxOpenCodeProviders = ocmodel.MaxOpenCodeProviders
const MaxOpenCodeProviderModels = ocmodel.MaxOpenCodeProviderModels
const MaxOpenCodeVariants = ocmodel.MaxOpenCodeVariants
const MaxOpenCodeCatalogID = ocmodel.MaxOpenCodeCatalogID
const MaxOpenCodeCatalogName = ocmodel.MaxOpenCodeCatalogName
const MaxOpenCodeCatalogText = ocmodel.MaxOpenCodeCatalogText

var ErrOpenCodeSessionNotFound = ocmodel.ErrOpenCodeSessionNotFound
var ErrOpenCodeMessageNotFound = ocmodel.ErrOpenCodeMessageNotFound
var ErrOpenCodeSessionBusy = ocmodel.ErrOpenCodeSessionBusy
var ErrOpenCodeRevertCommitted = ocmodel.ErrOpenCodeRevertCommitted
var ErrOpenCodeAgentNotFound = ocmodel.ErrOpenCodeAgentNotFound
var ErrOpenCodeModelNotFound = ocmodel.ErrOpenCodeModelNotFound
var ErrOpenCodeVariantUnsupported = ocmodel.ErrOpenCodeVariantUnsupported
var ErrOpenCodeModelUnavailable = ocmodel.ErrOpenCodeModelUnavailable

func SanitizeCatalogText(raw string, max int) string {
	return ocmodel.SanitizeCatalogText(raw, max)
}

func CopyAdapterAgents(in []AdapterAgentInfo) []AdapterAgentInfo {
	return ocmodel.CopyAdapterAgents(in)
}

func CopyAdapterProviders(in []AdapterProviderInfo) []AdapterProviderInfo {
	return ocmodel.CopyAdapterProviders(in)
}

func CopyAdapterModels(in []AdapterModelInfo) []AdapterModelInfo {
	return ocmodel.CopyAdapterModels(in)
}

func CopyAdapterModelsLimit(in []AdapterModelInfo, limit int) []AdapterModelInfo {
	return ocmodel.CopyAdapterModelsLimit(in, limit)
}

func OpenCodeEventFromMap(raw map[string]any) OpenCodeEvent {
	return ocmodel.OpenCodeEventFromMap(raw)
}

func MapGet(m map[string]any, key string) (map[string]any, bool) {
	return ocmodel.MapGet(m, key)
}

func GetStr(m map[string]any, key string) string {
	return ocmodel.GetStr(m, key)
}

func ExternalModelRefFromData(data map[string]any) (AdapterModelRef, bool) {
	return ocmodel.ExternalModelRefFromData(data)
}

func GetInt(m map[string]any, key string) int {
	return ocmodel.GetInt(m, key)
}

func GetBool(m map[string]any, key string) bool {
	return ocmodel.GetBool(m, key)
}

func ErrorText(v any) string {
	return ocmodel.ErrorText(v)
}

func OpenCodeEventSessionID(ev OpenCodeEvent) string {
	return ocmodel.OpenCodeEventSessionID(ev)
}

func TruncBytes(s string, max int) string {
	return ocmodel.TruncBytes(s, max)
}

func AuthHeaderFromValue(raw string) string {
	return ocmodel.AuthHeaderFromValue(raw)
}

func CleanDirPath(p string) string {
	return ocmodel.CleanDirPath(p)
}

func ValidateOpenCodeURL(raw string) (string, error) {
	return ocmodel.ValidateOpenCodeURL(raw)
}

func SameWorkspaceDir(a, b string) bool {
	return ocmodel.SameWorkspaceDir(a, b)
}
