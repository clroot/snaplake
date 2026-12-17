package web

import (
	"net/http"
	"strconv"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// QueryHandler handles /api/query and /api/snapshots/{snapshotId}/... schema/preview endpoints.
type QueryHandler struct {
	executeUseCase  port.ExecuteQueryUseCase
	describeUseCase port.DescribeTableUseCase
	previewUseCase  port.PreviewTableUseCase
}

// NewQueryHandler creates a QueryHandler.
func NewQueryHandler(
	executeUseCase port.ExecuteQueryUseCase,
	describeUseCase port.DescribeTableUseCase,
	previewUseCase port.PreviewTableUseCase,
) *QueryHandler {
	return &QueryHandler{
		executeUseCase:  executeUseCase,
		describeUseCase: describeUseCase,
		previewUseCase:  previewUseCase,
	}
}

// ExecuteQuery handles POST /api/query.
func (h *QueryHandler) ExecuteQuery(w http.ResponseWriter, r *http.Request) {
	var req ExecuteQueryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	var snapCtx *port.SnapshotContext
	if req.Context != nil {
		entries := make([]port.AliasedSnapshot, len(req.Context.Snapshots))
		for i, entry := range req.Context.Snapshots {
			entries[i] = port.AliasedSnapshot{
				SnapshotID: domain.SnapshotID(entry.SnapshotID),
				Alias:      entry.Alias,
			}
		}
		snapCtx = &port.SnapshotContext{Snapshots: entries}
	}

	res, err := h.executeUseCase.ExecuteQuery(r.Context(), port.ExecuteQueryCommand{
		SQL:     req.SQL,
		Limit:   defaultInt(req.Limit, 100),
		Offset:  defaultInt(req.Offset, 0),
		Context: snapCtx,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toQueryResultResponse(res))
}

// DescribeAllTables handles GET /api/snapshots/{snapshotId}/schema.
func (h *QueryHandler) DescribeAllTables(w http.ResponseWriter, r *http.Request) {
	snapshotID := domain.SnapshotID(r.PathValue("snapshotId"))
	schema, err := h.describeUseCase.DescribeAll(r.Context(), snapshotID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toSnapshotSchemaResponse(schema))
}

// DescribeTable handles GET /api/snapshots/{snapshotId}/tables/{tableName}/schema.
func (h *QueryHandler) DescribeTable(w http.ResponseWriter, r *http.Request) {
	snapshotID := domain.SnapshotID(r.PathValue("snapshotId"))
	tableName := r.PathValue("tableName")

	cols, err := h.describeUseCase.Describe(r.Context(), snapshotID, tableName)
	if err != nil {
		writeError(w, err)
		return
	}

	resp := make([]ColumnSchemaResponse, len(cols))
	for i, c := range cols {
		resp[i] = ColumnSchemaResponse{Name: c.Name, Type: c.Type}
	}
	writeJSON(w, http.StatusOK, resp)
}

// PreviewTable handles GET /api/snapshots/{snapshotId}/tables/{tableName}/preview.
func (h *QueryHandler) PreviewTable(w http.ResponseWriter, r *http.Request) {
	snapshotID := domain.SnapshotID(r.PathValue("snapshotId"))
	tableName := r.PathValue("tableName")

	q := r.URL.Query()
	var wherePtr *string
	if q.Has("where") {
		v := q.Get("where")
		wherePtr = &v
	}
	var orderByPtr *string
	if q.Has("orderBy") {
		v := q.Get("orderBy")
		orderByPtr = &v
	}

	limit := 100
	if rawLimit := q.Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			writeError(w, domain.NewBadRequestError("Invalid limit parameter"))
			return
		}
		limit = parsed
	}

	offset := 0
	if rawOffset := q.Get("offset"); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil {
			writeError(w, domain.NewBadRequestError("Invalid offset parameter"))
			return
		}
		offset = parsed
	}

	res, err := h.previewUseCase.Preview(r.Context(), port.PreviewTableCommand{
		SnapshotID: snapshotID,
		TableName:  tableName,
		Where:      wherePtr,
		OrderBy:    orderByPtr,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toQueryResultResponse(res))
}
