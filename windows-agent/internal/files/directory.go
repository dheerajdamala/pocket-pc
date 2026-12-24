package files

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const fileAttributeHidden = 0x02

type FileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	Size      int64  `json:"size"`
	Extension string `json:"extension,omitempty"`
	Modified  int64  `json:"modified"`
	Hidden    bool   `json:"hidden"`
}

type ListDirectoryResult struct {
	Path       string      `json:"path"`
	Total      int         `json:"total"`
	Offset     int         `json:"offset"`
	Limit      int         `json:"limit"`
	HasMore    bool        `json:"has_more"`
	FreeBytes  uint64      `json:"free_bytes"`
	Entries    []FileEntry `json:"entries"`
}

func ListDirectory(policy *Policy, rawPath string, offset, limit int, sortBy string, sortDesc, showHidden bool) (*ListDirectoryResult, error) {
	dirPath, err := policy.ValidatePath(rawPath)
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("read directory: %w", err)
	}

	var items []FileEntry
	for _, de := range dirEntries {
		full := filepath.Join(dirPath, de.Name())
		hidden := isHiddenFile(full, de.Name())
		if hidden && !showHidden {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		ext := ""
		if !de.IsDir() {
			ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(de.Name())), ".")
		}
		items = append(items, FileEntry{
			Name:      de.Name(),
			Path:      full,
			IsDir:     de.IsDir(),
			Size:      info.Size(),
			Extension: ext,
			Modified:  info.ModTime().Unix(),
			Hidden:    hidden,
		})
	}

	sortEntries(items, sortBy, sortDesc)

	total := len(items)
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	freeBytes, _ := FreeSpaceForPath(dirPath)

	return &ListDirectoryResult{
		Path:      dirPath,
		Total:     total,
		Offset:    offset,
		Limit:     limit,
		HasMore:   end < total,
		FreeBytes: freeBytes,
		Entries:   items[offset:end],
	}, nil
}

func CreateDirectory(policy *Policy, rawPath string) (string, error) {
	dirPath, err := policy.ValidatePath(rawPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		return "", fmt.Errorf("create directory: %w", err)
	}
	return dirPath, nil
}

func sortEntries(items []FileEntry, sortBy string, sortDesc bool) {
	sort.Slice(items, func(i, j int) bool {
		// Always group folders before files unless sorting explicitly by size/date
		if sortBy == "" || sortBy == "name" || sortBy == "type" {
			if items[i].IsDir != items[j].IsDir {
				return items[i].IsDir
			}
		}
		var less bool
		switch sortBy {
		case "size":
			less = items[i].Size < items[j].Size
		case "date":
			less = time.Unix(items[i].Modified, 0).Before(time.Unix(items[j].Modified, 0))
		case "type":
			less = strings.ToLower(items[i].Extension) < strings.ToLower(items[j].Extension)
		default:
			less = strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		}
		if sortDesc {
			return !less
		}
		return less
	})
}

func isHiddenFile(fullPath, name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return (attrs & fileAttributeHidden) != 0
}
