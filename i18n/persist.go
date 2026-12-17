package i18n

import (
	"encoding/json"
	"fmt"
	"os"
)

// cacheFileData is the persisted structure of the local cache file (it includes etag so that If-None-Match keeps working after a restart).
type cacheFileData struct {
	Version   string                       `json:"version"`
	ETag      string                       `json:"etag"`
	Languages []Language                   `json:"languages"`
	Entries   map[string]map[string]string `json:"entries"`
}

// saveCache writes the snapshot atomically to the local cache file (temp + rename).
// Failures only log a warning and do not affect the main flow; it is a no-op when cacheFile is not configured.
func (c *Client) saveCache(s *snapshot) {
	if c.cfg.cacheFile == "" || s == nil {
		return
	}
	data, err := json.Marshal(cacheFileData{
		Version:   s.version,
		ETag:      s.etag,
		Languages: s.languages,
		Entries:   s.entries,
	})
	if err != nil {
		c.cfg.logger.Warnf("i18n: marshal cache failed: %v", err)
		return
	}
	tmp := c.cfg.cacheFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		c.cfg.logger.Warnf("i18n: write cache tmp failed: %v", err)
		return
	}
	if err := os.Rename(tmp, c.cfg.cacheFile); err != nil {
		c.cfg.logger.Warnf("i18n: rename cache failed: %v", err)
		_ = os.Remove(tmp)
	}
}

// loadCache reads the snapshot from the local cache file. It returns (nil, err) when not configured / the file does not exist / it is corrupt / it has no version.
func (c *Client) loadCache() (*snapshot, error) {
	if c.cfg.cacheFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(c.cfg.cacheFile)
	if err != nil {
		return nil, err
	}
	var cf cacheFileData
	if err := json.Unmarshal(data, &cf); err != nil {
		return nil, fmt.Errorf("i18n: unmarshal cache: %w", err)
	}
	if cf.Version == "" {
		return nil, fmt.Errorf("i18n: cache missing version")
	}
	entries := cf.Entries
	if entries == nil {
		entries = map[string]map[string]string{}
	}
	return &snapshot{
		version:   cf.Version,
		etag:      cf.ETag,
		languages: cf.Languages,
		entries:   entries,
	}, nil
}
