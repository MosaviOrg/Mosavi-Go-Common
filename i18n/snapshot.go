package i18n

// Language is a language entry in the bundle.
type Language struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// snapshot is the in-memory snapshot of the full text set of one version; it is read-only once built and replaced atomically through atomic.Pointer.
//
//   - version: opaque version key (same as the ETag), used for logging / observability
//   - etag: the ETag header of the last response, used as the next If-None-Match
//   - languages: the list of enabled languages (for the consumer's information; not used for rendering)
//   - entries: key → (langCode → translation)
type snapshot struct {
	version   string
	etag      string
	languages []Language
	entries   map[string]map[string]string
}
