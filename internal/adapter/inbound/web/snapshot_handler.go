package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// SnapshotHandler handles /api/snapshots/* and /api/datasources/{id}/snapshot endpoints.
type SnapshotHandler struct {
	takeUseCase     port.TakeSnapshotUseCase
	getUseCase      port.GetSnapshotUseCase
	deleteUseCase   port.DeleteSnapshotUseCase
	metadataUseCase port.UpdateSnapshotMetadataUseCase
}

// NewSnapshotHandler creates a SnapshotHandler.
func NewSnapshotHandler(
	takeUseCase port.TakeSnapshotUseCase,
	getUseCase port.GetSnapshotUseCase,
	deleteUseCase port.DeleteSnapshotUseCase,
	metadataUseCase port.UpdateSnapshotMetadataUseCase,
) *SnapshotHandler {
	return &SnapshotHandler{
		takeUseCase:     takeUseCase,
		getUseCase:      getUseCase,
		deleteUseCase:   deleteUseCase,
		metadataUseCase: metadataUseCase,
	}
}

// GetAll handles GET /api/snapshots.
func (h *SnapshotHandler) GetAll(w http.ResponseWriter, r *http.Request) {
	dsID := r.URL.Query().Get("datasourceId")
	var (
		snapshots []*domain.SnapshotMeta
		err       error
	)
	if dsID != "" {
		snapshots, err = h.getUseCase.GetByDatasourceID(r.Context(), domain.DatasourceID(dsID))
	} else {
		snapshots, err = h.getUseCase.GetAll(r.Context())
	}
	if err != nil {
		writeError(w, err)
		return
	}

	resp := make([]SnapshotResponse, len(snapshots))
	for i, snap := range snapshots {
		resp[i] = toSnapshotResponse(snap)
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetByID handles GET /api/snapshots/{id}.
func (h *SnapshotHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	id := domain.SnapshotID(r.PathValue("id"))
	snap, err := h.getUseCase.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toSnapshotResponse(snap))
}

// Delete handles DELETE /api/snapshots/{id}.
func (h *SnapshotHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := domain.SnapshotID(r.PathValue("id"))
	if err := h.deleteUseCase.Delete(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdateMetadata handles PATCH /api/snapshots/{id}/metadata.
func (h *SnapshotHandler) UpdateMetadata(w http.ResponseWriter, r *http.Request) {
	id := domain.SnapshotID(r.PathValue("id"))
	var req UpdateSnapshotMetadataRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}

	snap, err := h.metadataUseCase.UpdateMetadata(r.Context(), port.UpdateSnapshotMetadataCommand{
		SnapshotID: id,
		Tags:       req.Tags,
		Memo:       req.Memo,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toSnapshotResponse(snap))
}

// TriggerSnapshot handles POST /api/datasources/{id}/snapshot.
func (h *SnapshotHandler) TriggerSnapshot(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	snap, err := h.takeUseCase.TakeSnapshot(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toSnapshotResponse(snap))
}
