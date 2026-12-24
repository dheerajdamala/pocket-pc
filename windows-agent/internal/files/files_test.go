package files

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	p := Policy{
		AllowedRoots:     []string{root},
		BlockedPaths:     []string{`C:\Windows`, `C:\Program Files`},
		MaxFileSizeBytes: 50 * 1024 * 1024,
		AllowDelete:      true,
		AllowSymlinks:    false,
	}
	return NewService(p, nil), root
}

func TestDriveEnumeration(t *testing.T) {
	p := DefaultPolicy()
	drives, err := ListDrives(&p)
	if err != nil {
		t.Fatalf("ListDrives: %v", err)
	}
	if len(drives) == 0 {
		t.Fatal("expected at least 1 logical drive")
	}
	t.Logf("Enumerated %d drives (first: %s %s free=%d)", len(drives), drives[0].Path, drives[0].DriveType, drives[0].FreeBytes)
}

func TestPathSecurityAndTraversalRejection(t *testing.T) {
	svc, root := newTestService(t)
	defer svc.Close()

	// Traversal escape
	if _, err := svc.Policy().ValidatePath(filepath.Join(root, `..\..\..\Windows\System32\cmd.exe`)); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}
	// Protected system path
	if _, err := svc.Policy().ValidatePath(`C:\Windows\System32`); err == nil {
		t.Fatal("expected C:\\Windows\\System32 to be rejected")
	}
	// Outside allowed root
	outside := t.TempDir()
	if _, err := svc.Policy().ValidatePath(outside); err == nil {
		t.Fatal("expected outside temp dir to be rejected")
	}
	// Symlink escape test (best effort if OS permits symlink creation without admin)
	linkPath := filepath.Join(root, "escape_link")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, vErr := svc.Policy().ValidatePath(filepath.Join(linkPath, "secret.txt")); vErr == nil {
			t.Fatal("expected symlink escape to be rejected")
		}
	}
}

func TestDirectoryCRUDPaginationAndSearch(t *testing.T) {
	svc, root := newTestService(t)
	defer svc.Close()

	sub := filepath.Join(root, "docs")
	if _, err := CreateDirectory(svc.Policy(), sub); err != nil {
		t.Fatalf("CreateDirectory: %v", err)
	}

	for i := 0; i < 5; i++ {
		name := filepath.Join(sub, "file_"+string(rune('a'+i))+".txt")
		if err := os.WriteFile(name, []byte("hello world"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Pagination
	page1, err := ListDirectory(svc.Policy(), sub, 0, 2, "name", false, false)
	if err != nil {
		t.Fatalf("ListDirectory page1: %v", err)
	}
	if len(page1.Entries) != 2 || !page1.HasMore || page1.Total != 5 {
		t.Fatalf("unexpected pagination: %+v", page1)
	}

	// Search
	found, err := SearchFiles(context.Background(), svc.Policy(), root, "file_c", false, 10)
	if err != nil || len(found) != 1 || found[0].Name != "file_c.txt" {
		t.Fatalf("SearchFiles failed: err=%v found=%+v", err, found)
	}

	// Rename, Copy, Move, Delete
	renamed, err := Rename(svc.Policy(), filepath.Join(sub, "file_a.txt"), "file_a_renamed.txt")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	copied, err := Copy(svc.Policy(), renamed, filepath.Join(sub, "file_a_copy.txt"), false)
	if err != nil {
		t.Fatalf("Copy: %v", err)
	}
	moved, err := Move(svc.Policy(), copied, filepath.Join(root, "moved.txt"), false)
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	// Delete without confirm must fail
	if err := Delete(svc.Policy(), moved, false); err == nil {
		t.Fatal("expected delete without confirm=true to fail")
	}
	// Delete root must fail
	if err := Delete(svc.Policy(), root, true); err == nil {
		t.Fatal("expected delete of policy root to fail")
	}
	if err := Delete(svc.Policy(), moved, true); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

func TestChunkedUploadDownloadResumeAndSHA256(t *testing.T) {
	svc, root := newTestService(t)
	defer svc.Close()

	// 2.5 MiB test payload
	payload := make([]byte, 2*1024*1024+512*1024)
	for i := range payload {
		payload[i] = byte(i * 31)
	}
	sum := sha256.Sum256(payload)
	expectedHash := hex.EncodeToString(sum[:])

	start := time.Now()
	st, chunkSize, err := svc.transfers.UploadInit(root, "bigtest.bin", int64(len(payload)), expectedHash, "rename")
	if err != nil {
		t.Fatalf("UploadInit: %v", err)
	}

	for off := 0; off < len(payload); off += chunkSize {
		end := off + chunkSize
		if end > len(payload) {
			end = len(payload)
		}
		b64 := base64.StdEncoding.EncodeToString(payload[off:end])
		if _, err := svc.transfers.UploadChunk(st.TransferID, int64(off), b64); err != nil {
			t.Fatalf("UploadChunk(%d): %v", off, err)
		}
	}

	doneSt, err := svc.transfers.UploadComplete(st.TransferID)
	if err != nil {
		t.Fatalf("UploadComplete: %v", err)
	}
	if doneSt.ExpectedSHA256 != expectedHash {
		t.Fatalf("hash mismatch: got %s want %s", doneSt.ExpectedSHA256, expectedHash)
	}
	t.Logf("Uploaded %d bytes in %v (%.2f MB/s)", len(payload), time.Since(start), float64(len(payload))/1024/1024/time.Since(start).Seconds())

	// Duplicate filename resolution
	stDup, _, err := svc.transfers.UploadInit(root, "bigtest.bin", 4, "", "rename")
	if err != nil {
		t.Fatalf("UploadInit duplicate: %v", err)
	}
	if !strings.Contains(stDup.Filename, "(1)") {
		t.Fatalf("expected duplicate filename with (1), got %s", stDup.Filename)
	}
	_ = svc.transfers.Cancel(stDup.TransferID)

	// Download + Resume from mid-offset
	dlSt, dlChunk, err := svc.transfers.DownloadInit(doneSt.FinalPath, int64(len(payload)/2))
	if err != nil {
		t.Fatalf("DownloadInit resume: %v", err)
	}
	var downloaded int
	for off := dlSt.BytesTransferred; off < dlSt.TotalBytes; {
		b64, eof, nextOff, err := svc.transfers.DownloadChunk(dlSt.TransferID, off, dlChunk)
		if err != nil {
			t.Fatalf("DownloadChunk: %v", err)
		}
		raw, _ := base64.StdEncoding.DecodeString(b64)
		downloaded += len(raw)
		off = nextOff
		if eof {
			break
		}
	}
	if downloaded != len(payload)-len(payload)/2 {
		t.Fatalf("resumed download byte count mismatch: got %d", downloaded)
	}
	if _, err := svc.transfers.DownloadComplete(dlSt.TransferID); err != nil {
		t.Fatalf("DownloadComplete: %v", err)
	}

	// Session authorization boundary via HandleMessage
	badRespRaw := svc.HandleMessage(context.Background(), "peer-1", "valid-session", []byte(`{"req_id":"1","session_id":"wrong-session","op":"list_drives"}`))
	var badResp Response
	_ = json.Unmarshal(badRespRaw, &badResp)
	if badResp.OK || badResp.ErrorCode != "unauthorized" {
		t.Fatalf("expected unauthorized response, got %+v", badResp)
	}
}
