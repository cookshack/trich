package logic

// Small exported bridges for the stdlib-only Go launcher (todo 085). The
// launcher lives in internal/launcher so it does not collide with service
// internals, but reuses the 084 option/schema sanitizer instead of duplicating
// it.

// LauncherSanitizeOptionMeta exposes the schema option_meta sanitizer to the
// Go launcher. It is byte-compatible with trich-option-schema.mjs
// sanitizeOptionMeta.
func LauncherSanitizeOptionMeta(rawMeta map[string]any, options map[string]any) map[string]any {
	return sanitizeOptionMetaGo(rawMeta, options)
}
