package files

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/pocketpc/windows-agent/internal/audit"
)

type Request struct {
	ReqID     string          `json:"req_id"`
	SessionID string          `json:"session_id"`
	Op        string          `json:"op"`
	Params    json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	ReqID     string `json:"req_id"`
	Op        string `json:"op"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code,omitempty"`
	Error     string `json:"error,omitempty"`
	Data      any    `json:"data,omitempty"`
}

type Service struct {
	policy    Policy
	transfers *TransferManager
	audit     *audit.Logger
}

func NewService(policy Policy, aud *audit.Logger) *Service {
	p := policy
	return &Service{
		policy:    p,
		transfers: NewTransferManager(&p),
		audit:     aud,
	}
}

func (s *Service) Policy() *Policy { return &s.policy }
func (s *Service) Close()          { s.transfers.CloseAll() }

func (s *Service) HandleMessage(ctx context.Context, peerID, expectedSessionID string, raw []byte) []byte {
	var req Request
	if err := json.Unmarshal(raw, &req); err != nil {
		return mustMarshal(Response{OK: false, ErrorCode: "bad_request", Error: "malformed JSON"})
	}
	if req.SessionID != expectedSessionID {
		s.auditLog("files", req.Op, peerID, "denied", "session_id mismatch")
		return mustMarshal(Response{ReqID: req.ReqID, Op: req.Op, OK: false, ErrorCode: "unauthorized", Error: "invalid session_id"})
	}

	data, errCode, err := s.dispatch(ctx, peerID, req)
	if err != nil {
		return mustMarshal(Response{
			ReqID:     req.ReqID,
			Op:        req.Op,
			OK:        false,
			ErrorCode: errCode,
			Error:     err.Error(),
		})
	}
	return mustMarshal(Response{
		ReqID: req.ReqID,
		Op:    req.Op,
		OK:    true,
		Data:  data,
	})
}

func (s *Service) dispatch(ctx context.Context, peerID string, req Request) (any, string, error) {
	switch req.Op {
	case "list_drives":
		drives, err := ListDrives(&s.policy)
		return map[string]any{"drives": drives, "allowed_roots": s.policy.AllowedRoots}, "io_error", err

	case "list_directory":
		var p struct {
			Path       string `json:"path"`
			Offset     int    `json:"offset"`
			Limit      int    `json:"limit"`
			SortBy     string `json:"sort_by"`
			SortDesc   bool   `json:"sort_desc"`
			ShowHidden bool   `json:"show_hidden"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		res, err := ListDirectory(&s.policy, p.Path, p.Offset, p.Limit, p.SortBy, p.SortDesc, p.ShowHidden)
		return res, "access_or_io_error", err

	case "search_files":
		var p struct {
			Root       string `json:"root"`
			Query      string `json:"query"`
			ShowHidden bool   `json:"show_hidden"`
			MaxResults int    `json:"max_results"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		entries, err := SearchFiles(ctx, &s.policy, p.Root, p.Query, p.ShowHidden, p.MaxResults)
		return map[string]any{"entries": entries}, "search_error", err

	case "create_directory":
		var p struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		created, err := CreateDirectory(&s.policy, p.Path)
		s.auditLog("files", "create_directory", peerID, outcome(err), created)
		return map[string]string{"path": created}, "io_error", err

	case "rename":
		var p struct {
			Path    string `json:"path"`
			NewName string `json:"new_name"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		dst, err := Rename(&s.policy, p.Path, p.NewName)
		s.auditLog("files", "rename", peerID, outcome(err), p.Path+" -> "+dst)
		return map[string]string{"path": dst}, "io_error", err

	case "copy":
		var p struct {
			Src       string `json:"src"`
			Dst       string `json:"dst"`
			Overwrite bool   `json:"overwrite"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		dst, err := Copy(&s.policy, p.Src, p.Dst, p.Overwrite)
		s.auditLog("files", "copy", peerID, outcome(err), p.Src+" -> "+dst)
		return map[string]string{"path": dst}, "io_error", err

	case "move":
		var p struct {
			Src       string `json:"src"`
			Dst       string `json:"dst"`
			Overwrite bool   `json:"overwrite"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		dst, err := Move(&s.policy, p.Src, p.Dst, p.Overwrite)
		s.auditLog("files", "move", peerID, outcome(err), p.Src+" -> "+dst)
		return map[string]string{"path": dst}, "io_error", err

	case "delete":
		var p struct {
			Path    string `json:"path"`
			Confirm bool   `json:"confirm"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := Delete(&s.policy, p.Path, p.Confirm)
		s.auditLog("files", "delete", peerID, outcome(err), p.Path)
		return map[string]bool{"deleted": err == nil}, "delete_error", err

	case "upload_init":
		var p struct {
			Dir             string `json:"dir"`
			Filename        string `json:"filename"`
			Size            int64  `json:"size"`
			SHA256          string `json:"sha256"`
			DuplicatePolicy string `json:"duplicate_policy"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		st, chunkSize, err := s.transfers.UploadInit(p.Dir, p.Filename, p.Size, p.SHA256, p.DuplicatePolicy)
		s.auditLog("files", "upload_init", peerID, outcome(err), p.Filename)
		if err != nil {
			return nil, "upload_init_error", err
		}
		return map[string]any{"transfer_id": st.TransferID, "chunk_size": chunkSize, "offset": 0, "final_path": st.FinalPath}, "", nil

	case "upload_chunk":
		var p struct {
			TransferID string `json:"transfer_id"`
			Offset     int64  `json:"offset"`
			DataB64    string `json:"data_b64"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		off, err := s.transfers.UploadChunk(p.TransferID, p.Offset, p.DataB64)
		return map[string]any{"transfer_id": p.TransferID, "offset": off}, "upload_chunk_error", err

	case "upload_complete":
		var p struct {
			TransferID string `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		st, err := s.transfers.UploadComplete(p.TransferID)
		s.auditLog("files", "upload_complete", peerID, outcome(err), p.TransferID)
		return st, "upload_complete_error", err

	case "download_init":
		var p struct {
			Path   string `json:"path"`
			Offset int64  `json:"offset"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		st, chunkSize, err := s.transfers.DownloadInit(p.Path, p.Offset)
		s.auditLog("files", "download_init", peerID, outcome(err), p.Path)
		if err != nil {
			return nil, "download_init_error", err
		}
		return map[string]any{
			"transfer_id": st.TransferID,
			"filename":    st.Filename,
			"size":        st.TotalBytes,
			"sha256":      st.ExpectedSHA256,
			"chunk_size":  chunkSize,
			"offset":      st.BytesTransferred,
		}, "", nil

	case "download_chunk":
		var p struct {
			TransferID string `json:"transfer_id"`
			Offset     int64  `json:"offset"`
			Length     int    `json:"length"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		dataB64, eof, nextOff, err := s.transfers.DownloadChunk(p.TransferID, p.Offset, p.Length)
		return map[string]any{
			"transfer_id": p.TransferID,
			"offset":      p.Offset,
			"next_offset": nextOff,
			"data_b64":    dataB64,
			"eof":         eof,
		}, "download_chunk_error", err

	case "download_complete":
		var p struct {
			TransferID string `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		st, err := s.transfers.DownloadComplete(p.TransferID)
		return st, "download_complete_error", err

	case "transfer_cancel":
		var p struct {
			TransferID string `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		err := s.transfers.Cancel(p.TransferID)
		return map[string]bool{"cancelled": err == nil}, "transfer_cancel_error", err

	case "transfer_resume", "transfer_status":
		var p struct {
			TransferID string `json:"transfer_id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, "bad_params", err
		}
		st, err := s.transfers.Status(p.TransferID)
		return st, "transfer_status_error", err

	default:
		return nil, "unknown_op", fmt.Errorf("unsupported file operation: %s", req.Op)
	}
}

func (s *Service) auditLog(cat, act, dev, out, detail string) {
	if s.audit != nil {
		s.audit.Log(cat, act, dev, out, detail)
	}
}

func outcome(err error) string {
	if err != nil {
		return "denied_or_error"
	}
	return "ok"
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
