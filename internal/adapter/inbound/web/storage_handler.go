package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// StorageHandler handles /api/storage/* endpoints.
type StorageHandler struct {
	getUseCase     port.GetStorageSettingsUseCase
	updateUseCase  port.UpdateStorageSettingsUseCase
	testUseCase    port.TestStorageConnectionUseCase
	storageManager port.StorageManager
}

// NewStorageHandler creates a StorageHandler.
func NewStorageHandler(
	getUseCase port.GetStorageSettingsUseCase,
	updateUseCase port.UpdateStorageSettingsUseCase,
	testUseCase port.TestStorageConnectionUseCase,
	storageManager port.StorageManager,
) *StorageHandler {
	return &StorageHandler{
		getUseCase:     getUseCase,
		updateUseCase:  updateUseCase,
		testUseCase:    testUseCase,
		storageManager: storageManager,
	}
}

// GetSettings handles GET /api/storage.
func (h *StorageHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := h.getUseCase.GetSettings(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	if cfg == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, toStorageSettingsResponse(cfg))
}

// UpdateSettings handles PUT /api/storage.
func (h *StorageHandler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req UpdateStorageSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	storageType, err := domain.ParseStorageType(req.StorageType)
	if err != nil {
		writeError(w, err)
		return
	}

	cfg, err := h.updateUseCase.Update(r.Context(), port.UpdateStorageSettingsCommand{
		StorageType: storageType,
		LocalPath:   req.LocalPath,
		S3Bucket:    req.S3Bucket,
		S3Region:    req.S3Region,
		S3Endpoint:  req.S3Endpoint,
		S3AccessKey: req.S3AccessKey,
		S3SecretKey: req.S3SecretKey,
		SMBHost:     req.SMBHost,
		SMBPort:     req.SMBPort,
		SMBShare:    req.SMBShare,
		SMBPath:     req.SMBPath,
		SMBDomain:   req.SMBDomain,
		SMBUsername: req.SMBUsername,
		SMBPassword: req.SMBPassword,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStorageSettingsResponse(cfg))
}

// TestConnection handles POST /api/storage/test.
func (h *StorageHandler) TestConnection(w http.ResponseWriter, r *http.Request) {
	ok, err := h.testUseCase.Test(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, StorageTestResponse{Success: ok})
}

// GetCacheStatus handles GET /api/storage/cache.
func (h *StorageHandler) GetCacheStatus(w http.ResponseWriter, _ *http.Request) {
	info, err := h.storageManager.GetCacheInfo()
	if err != nil {
		writeError(w, err)
		return
	}
	if info == nil {
		writeJSON(w, http.StatusOK, StorageCacheResponse{Enabled: false, FileCount: 0, TotalSizeBytes: 0})
		return
	}
	writeJSON(w, http.StatusOK, StorageCacheResponse{
		Enabled:        true,
		FileCount:      info.FileCount,
		TotalSizeBytes: info.TotalSizeBytes,
	})
}

// ClearCache handles DELETE /api/storage/cache.
func (h *StorageHandler) ClearCache(w http.ResponseWriter, _ *http.Request) {
	if err := h.storageManager.ClearCache(); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
