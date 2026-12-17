package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// CompareHandler handles /api/compare/* endpoints.
type CompareHandler struct {
	statsUseCase       port.CompareStatsUseCase
	rowsUseCase        port.CompareRowsUseCase
	diffUseCase        port.CompareDiffUseCase
	unifiedDiffUseCase port.CompareUnifiedDiffUseCase
	schemaUseCase      port.CompareSchemaUseCase
}

// NewCompareHandler creates a CompareHandler.
func NewCompareHandler(
	statsUseCase port.CompareStatsUseCase,
	rowsUseCase port.CompareRowsUseCase,
	diffUseCase port.CompareDiffUseCase,
	unifiedDiffUseCase port.CompareUnifiedDiffUseCase,
	schemaUseCase port.CompareSchemaUseCase,
) *CompareHandler {
	return &CompareHandler{
		statsUseCase:       statsUseCase,
		rowsUseCase:        rowsUseCase,
		diffUseCase:        diffUseCase,
		unifiedDiffUseCase: unifiedDiffUseCase,
		schemaUseCase:      schemaUseCase,
	}
}

// CompareStats handles POST /api/compare/stats.
func (h *CompareHandler) CompareStats(w http.ResponseWriter, r *http.Request) {
	var req CompareStatsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	res, err := h.statsUseCase.CompareStats(r.Context(), port.CompareStatsCommand{
		LeftSnapshotID:  domain.SnapshotID(req.LeftSnapshotID),
		RightSnapshotID: domain.SnapshotID(req.RightSnapshotID),
		TableName:       req.TableName,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStatsResultResponse(res))
}

// CompareRows handles POST /api/compare/rows.
func (h *CompareHandler) CompareRows(w http.ResponseWriter, r *http.Request) {
	var req CompareRowsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	res, err := h.rowsUseCase.CompareRows(r.Context(), port.CompareRowsCommand{
		LeftSnapshotID:  domain.SnapshotID(req.LeftSnapshotID),
		RightSnapshotID: domain.SnapshotID(req.RightSnapshotID),
		TableName:       req.TableName,
		Limit:           defaultInt(req.Limit, 100),
		Offset:          defaultInt(req.Offset, 0),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, RowsCompareResultResponse{
		Added:   toQueryResultResponse(res.Added),
		Removed: toQueryResultResponse(res.Removed),
	})
}

// UnifiedDiff handles POST /api/compare/unified-diff.
func (h *CompareHandler) UnifiedDiff(w http.ResponseWriter, r *http.Request) {
	var req UnifiedDiffRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	res, err := h.unifiedDiffUseCase.CompareUnifiedDiff(r.Context(), port.CompareUnifiedDiffCommand{
		LeftSnapshotID:  domain.SnapshotID(req.LeftSnapshotID),
		RightSnapshotID: domain.SnapshotID(req.RightSnapshotID),
		TableName:       req.TableName,
		Limit:           defaultInt(req.Limit, 100),
		Offset:          defaultInt(req.Offset, 0),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUnifiedDiffResponse(res))
}

// CompareSchema handles POST /api/compare/schema.
func (h *CompareHandler) CompareSchema(w http.ResponseWriter, r *http.Request) {
	var req CompareSchemaRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	res, err := h.schemaUseCase.CompareSchema(r.Context(), port.CompareSchemaCommand{
		LeftSnapshotID:  domain.SnapshotID(req.LeftSnapshotID),
		RightSnapshotID: domain.SnapshotID(req.RightSnapshotID),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toSchemaChangeResultResponse(res))
}

// CompareDiff handles POST /api/compare/diff.
func (h *CompareHandler) CompareDiff(w http.ResponseWriter, r *http.Request) {
	var req CompareDiffRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	res, err := h.diffUseCase.CompareDiff(r.Context(), port.CompareDiffCommand{
		LeftSnapshotID:  domain.SnapshotID(req.LeftSnapshotID),
		RightSnapshotID: domain.SnapshotID(req.RightSnapshotID),
		TableName:       req.TableName,
		PrimaryKeys:     req.PrimaryKeys,
		Limit:           defaultInt(req.Limit, 100),
		Offset:          defaultInt(req.Offset, 0),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toQueryResultResponse(res))
}
