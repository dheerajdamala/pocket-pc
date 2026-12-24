package files

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const DefaultChunkSize = 64 * 1024

type TransferDirection string

const (
	DirectionUpload   TransferDirection = "upload"
	DirectionDownload TransferDirection = "download"
)

type TransferState struct {
	TransferID       string            `json:"transfer_id"`
	Direction        TransferDirection `json:"direction"`
	Filename         string            `json:"filename"`
	FinalPath        string            `json:"final_path"`
	TempPath         string            `json:"temp_path,omitempty"`
	TotalBytes       int64             `json:"total_bytes"`
	BytesTransferred int64             `json:"bytes_transferred"`
	ExpectedSHA256   string            `json:"sha256,omitempty"`
	State            string            `json:"state"` // active, completed, cancelled, failed
	DuplicatePolicy  string            `json:"duplicate_policy,omitempty"`
	file             *os.File
}

type TransferManager struct {
	mu        sync.Mutex
	policy    *Policy
	transfers map[string]*TransferState
}

func NewTransferManager(policy *Policy) *TransferManager {
	return &TransferManager{
		policy:    policy,
		transfers: make(map[string]*TransferState),
	}
}

func (tm *TransferManager) UploadInit(rawDir, filename string, size int64, expectedSHA256, dupPolicy string) (*TransferState, int, error) {
	if filename == "" || strings.ContainsAny(filename, `/\:*?"<>|`) {
		return nil, 0, fmt.Errorf("invalid filename")
	}
	if size < 0 {
		return nil, 0, fmt.Errorf("invalid file size")
	}
	if tm.policy.MaxFileSizeBytes > 0 && size > tm.policy.MaxFileSizeBytes {
		return nil, 0, fmt.Errorf("file size %d exceeds configured limit %d", size, tm.policy.MaxFileSizeBytes)
	}

	dirPath, err := tm.policy.ValidatePath(rawDir)
	if err != nil {
		return nil, 0, err
	}

	freeBytes, err := FreeSpaceForPath(dirPath)
	if err == nil && uint64(size) > freeBytes {
		return nil, 0, fmt.Errorf("insufficient storage: need %d bytes, available %d bytes", size, freeBytes)
	}

	finalPath, err := tm.policy.ValidatePath(filepath.Join(dirPath, filename))
	if err != nil {
		return nil, 0, err
	}

	switch dupPolicy {
	case "", "rename":
		dupPolicy = "rename"
		if _, err := os.Stat(finalPath); err == nil {
			finalPath = resolveDuplicatePath(finalPath)
		}
	case "overwrite":
	case "fail":
		if _, err := os.Stat(finalPath); err == nil {
			return nil, 0, fmt.Errorf("destination file already exists")
		}
	default:
		return nil, 0, fmt.Errorf("invalid duplicate_policy: %s", dupPolicy)
	}

	tmpDir := filepath.Join(dirPath, ".pocketpc-tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, 0, fmt.Errorf("create temp dir: %w", err)
	}

	id := newTransferID()
	tempPath := filepath.Join(tmpDir, id+".part")
	f, err := os.OpenFile(tempPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, 0, fmt.Errorf("create temp file: %w", err)
	}

	st := &TransferState{
		TransferID:      id,
		Direction:       DirectionUpload,
		Filename:        filepath.Base(finalPath),
		FinalPath:       finalPath,
		TempPath:        tempPath,
		TotalBytes:      size,
		ExpectedSHA256:  strings.ToLower(strings.TrimSpace(expectedSHA256)),
		State:           "active",
		DuplicatePolicy: dupPolicy,
		file:            f,
	}

	tm.mu.Lock()
	tm.transfers[id] = st
	tm.mu.Unlock()
	return st, DefaultChunkSize, nil
}

func (tm *TransferManager) UploadChunk(transferID string, offset int64, dataB64 string) (int64, error) {
	raw, err := base64.StdEncoding.DecodeString(dataB64)
	if err != nil {
		return 0, fmt.Errorf("invalid chunk base64: %w", err)
	}
	if len(raw) > 256*1024 {
		return 0, fmt.Errorf("chunk exceeds 256 KiB limit")
	}

	tm.mu.Lock()
	st, ok := tm.transfers[transferID]
	if !ok || st.Direction != DirectionUpload || st.State != "active" {
		tm.mu.Unlock()
		return 0, fmt.Errorf("upload transfer not active")
	}
	if offset != st.BytesTransferred {
		cur := st.BytesTransferred
		tm.mu.Unlock()
		return cur, fmt.Errorf("offset mismatch: expected %d, got %d", cur, offset)
	}
	if st.BytesTransferred+int64(len(raw)) > st.TotalBytes {
		tm.mu.Unlock()
		return st.BytesTransferred, fmt.Errorf("upload exceeds declared total size")
	}
	f := st.file
	tm.mu.Unlock()

	if _, err := f.WriteAt(raw, offset); err != nil {
		return offset, fmt.Errorf("write chunk: %w", err)
	}

	tm.mu.Lock()
	st.BytesTransferred += int64(len(raw))
	cur := st.BytesTransferred
	tm.mu.Unlock()
	return cur, nil
}

func (tm *TransferManager) UploadComplete(transferID string) (*TransferState, error) {
	tm.mu.Lock()
	st, ok := tm.transfers[transferID]
	if !ok || st.Direction != DirectionUpload {
		tm.mu.Unlock()
		return nil, fmt.Errorf("unknown upload transfer")
	}
	if st.BytesTransferred != st.TotalBytes {
		tm.mu.Unlock()
		return nil, fmt.Errorf("incomplete upload: %d/%d bytes", st.BytesTransferred, st.TotalBytes)
	}
	f := st.file
	st.file = nil
	tm.mu.Unlock()

	if f != nil {
		_ = f.Sync()
		_ = f.Close()
	}

	actualHash, err := hashFileSHA256(st.TempPath)
	if err != nil {
		_ = os.Remove(st.TempPath)
		return nil, fmt.Errorf("sha256 failed: %w", err)
	}
	if st.ExpectedSHA256 != "" && actualHash != st.ExpectedSHA256 {
		_ = os.Remove(st.TempPath)
		tm.mu.Lock()
		st.State = "failed"
		tm.mu.Unlock()
		return nil, fmt.Errorf("sha256 mismatch: expected %s, got %s", st.ExpectedSHA256, actualHash)
	}

	if err := os.Rename(st.TempPath, st.FinalPath); err != nil {
		_ = os.Remove(st.TempPath)
		return nil, fmt.Errorf("commit uploaded file: %w", err)
	}

	tm.mu.Lock()
	st.ExpectedSHA256 = actualHash
	st.State = "completed"
	cp := *st
	tm.mu.Unlock()
	return &cp, nil
}

func (tm *TransferManager) DownloadInit(rawPath string, offset int64) (*TransferState, int, error) {
	filePath, err := tm.policy.ValidatePath(rawPath)
	if err != nil {
		return nil, 0, err
	}
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return nil, 0, fmt.Errorf("cannot download a directory directly")
	}
	if tm.policy.MaxFileSizeBytes > 0 && info.Size() > tm.policy.MaxFileSizeBytes {
		return nil, 0, fmt.Errorf("file size exceeds configured limit")
	}
	if offset < 0 || offset > info.Size() {
		return nil, 0, fmt.Errorf("invalid download resume offset")
	}

	hash, err := hashFileSHA256(filePath)
	if err != nil {
		return nil, 0, fmt.Errorf("compute sha256: %w", err)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, 0, fmt.Errorf("open file: %w", err)
	}

	id := newTransferID()
	st := &TransferState{
		TransferID:       id,
		Direction:        DirectionDownload,
		Filename:         filepath.Base(filePath),
		FinalPath:        filePath,
		TotalBytes:       info.Size(),
		BytesTransferred: offset,
		ExpectedSHA256:   hash,
		State:            "active",
		file:             f,
	}

	tm.mu.Lock()
	tm.transfers[id] = st
	tm.mu.Unlock()
	return st, DefaultChunkSize, nil
}

func (tm *TransferManager) DownloadChunk(transferID string, offset int64, length int) (string, bool, int64, error) {
	if length <= 0 || length > 256*1024 {
		length = DefaultChunkSize
	}

	tm.mu.Lock()
	st, ok := tm.transfers[transferID]
	if !ok || st.Direction != DirectionDownload || st.State != "active" {
		tm.mu.Unlock()
		return "", false, 0, fmt.Errorf("download transfer not active")
	}
	f := st.file
	total := st.TotalBytes
	tm.mu.Unlock()

	if offset < 0 || offset > total {
		return "", false, offset, fmt.Errorf("offset out of range")
	}

	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return "", false, offset, fmt.Errorf("read chunk: %w", err)
	}
	nextOffset := offset + int64(n)
	eof := nextOffset >= total

	tm.mu.Lock()
	if nextOffset > st.BytesTransferred {
		st.BytesTransferred = nextOffset
	}
	tm.mu.Unlock()

	return base64.StdEncoding.EncodeToString(buf[:n]), eof, nextOffset, nil
}

func (tm *TransferManager) DownloadComplete(transferID string) (*TransferState, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	st, ok := tm.transfers[transferID]
	if !ok || st.Direction != DirectionDownload {
		return nil, fmt.Errorf("unknown download transfer")
	}
	if st.file != nil {
		_ = st.file.Close()
		st.file = nil
	}
	st.State = "completed"
	cp := *st
	return &cp, nil
}

func (tm *TransferManager) Cancel(transferID string) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	st, ok := tm.transfers[transferID]
	if !ok {
		return fmt.Errorf("unknown transfer")
	}
	if st.file != nil {
		_ = st.file.Close()
		st.file = nil
	}
	if st.TempPath != "" {
		_ = os.Remove(st.TempPath)
	}
	st.State = "cancelled"
	return nil
}

func (tm *TransferManager) Status(transferID string) (*TransferState, error) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	st, ok := tm.transfers[transferID]
	if !ok {
		return nil, fmt.Errorf("unknown transfer")
	}
	cp := *st
	cp.file = nil
	return &cp, nil
}

func (tm *TransferManager) CloseAll() {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	for _, st := range tm.transfers {
		if st.file != nil {
			_ = st.file.Close()
			st.file = nil
		}
		if st.State == "active" && st.TempPath != "" {
			_ = os.Remove(st.TempPath)
			st.State = "cancelled"
		}
	}
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func newTransferID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
