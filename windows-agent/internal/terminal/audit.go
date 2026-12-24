package terminal

import (
	"fmt"
	"strings"

	"github.com/pocketpc/windows-agent/internal/audit"
)

type AuditHelper struct {
	logger *audit.Logger
}

func NewAuditHelper(logger *audit.Logger) *AuditHelper {
	return &AuditHelper{logger: logger}
}

func (a *AuditHelper) Log(action, peerID, outcome, detail string) {
	if a == nil || a.logger == nil {
		return
	}
	a.logger.Log("terminal", action, peerID, outcome, detail)
}

func (a *AuditHelper) LogCommand(peerID, termID, shell, data string) {
	sanitized := strings.ReplaceAll(strings.ReplaceAll(data, "\r", ""), "\n", " ")
	if len(sanitized) > 200 {
		sanitized = sanitized[:200] + "..."
	}
	a.Log("input", peerID, "ok", fmt.Sprintf("term_id=%s shell=%s cmd=%q", termID, shell, sanitized))
}
