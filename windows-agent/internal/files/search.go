package files

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
)

func SearchFiles(ctx context.Context, policy *Policy, rawRoot, query string, showHidden bool, maxResults int) ([]FileEntry, error) {
	root, err := policy.ValidatePath(rawRoot)
	if err != nil {
		return nil, err
	}
	if maxResults <= 0 || maxResults > 500 {
		maxResults = 100
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}

	var results []FileEntry
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if path != root {
			if _, vErr := policy.ValidatePath(path); vErr != nil {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		hidden := isHiddenFile(path, d.Name())
		if hidden && !showHidden {
			if d.IsDir() && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.Contains(strings.ToLower(d.Name()), q) {
			info, iErr := d.Info()
			if iErr == nil {
				ext := ""
				if !d.IsDir() {
					ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(d.Name())), ".")
				}
				results = append(results, FileEntry{
					Name:      d.Name(),
					Path:      path,
					IsDir:     d.IsDir(),
					Size:      info.Size(),
					Extension: ext,
					Modified:  info.ModTime().Unix(),
					Hidden:    hidden,
				})
				if len(results) >= maxResults {
					return fs.SkipAll
				}
			}
		}
		return nil
	})

	return results, nil
}
