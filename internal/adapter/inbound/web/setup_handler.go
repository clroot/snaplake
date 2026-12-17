package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// SetupHandler handles /api/setup/* endpoints.
type SetupHandler struct {
	initUseCase    port.InitializeSystemUseCase
	statusUseCase  port.GetSetupStatusUseCase
	storageManager port.StorageManager
}

// NewSetupHandler creates a SetupHandler.
func NewSetupHandler(
	initUseCase port.InitializeSystemUseCase,
	statusUseCase port.GetSetupStatusUseCase,
	storageManager port.StorageManager,
) *SetupHandler {
	return &SetupHandler{
		initUseCase:    initUseCase,
		statusUseCase:  statusUseCase,
		storageManager: storageManager,
	}
}

// GetStatus handles GET /api/setup/status.
func (h *SetupHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.statusUseCase.GetStatus(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, SetupStatusResponse{Initialized: status.Initialized})
}

// Initialize handles POST /api/setup/initialize.
func (h *SetupHandler) Initialize(w http.ResponseWriter, r *http.Request) {
	var req InitializeRequest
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

	err = h.initUseCase.Initialize(r.Context(), port.InitializeSystemCommand{
		AdminUsername: req.AdminUsername,
		AdminPassword: req.AdminPassword,
		StorageType:   storageType,
		LocalPath:     req.LocalPath,
		S3Bucket:      req.S3Bucket,
		S3Region:      req.S3Region,
		S3Endpoint:    req.S3Endpoint,
		S3AccessKey:   req.S3AccessKey,
		S3SecretKey:   req.S3SecretKey,
		SMBHost:       req.SMBHost,
		SMBPort:       req.SMBPort,
		SMBShare:      req.SMBShare,
		SMBPath:       req.SMBPath,
		SMBDomain:     req.SMBDomain,
		SMBUsername:   req.SMBUsername,
		SMBPassword:   req.SMBPassword,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// TestStorage handles POST /api/setup/test-storage.
func (h *SetupHandler) TestStorage(w http.ResponseWriter, r *http.Request) {
	var req TestStorageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	status, err := h.statusUseCase.GetStatus(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	if status.Initialized {
		writeError(w, domain.NewBadRequestError("Setup storage test is only available before initialization"))
		return
	}

	storageType, err := domain.ParseStorageType(req.StorageType)
	if err != nil {
		writeError(w, err)
		return
	}

	var cfg *domain.StorageConfig
	switch storageType {
	case domain.StorageTypeLocal:
		if req.LocalPath == nil {
			writeError(w, domain.NewBadRequestError("Local path is required for LOCAL storage"))
			return
		}
		cfg, err = domain.NewLocalStorageConfig(*req.LocalPath)
	case domain.StorageTypeS3:
		if req.S3Bucket == nil {
			writeError(w, domain.NewBadRequestError("S3 bucket is required for S3 storage"))
			return
		}
		if req.S3Region == nil {
			writeError(w, domain.NewBadRequestError("S3 region is required for S3 storage"))
			return
		}
		cfg, err = domain.NewS3StorageConfig(*req.S3Bucket, *req.S3Region, req.S3Endpoint, req.S3AccessKey, req.S3SecretKey)
	case domain.StorageTypeSMB:
		if req.SMBPort != nil && *req.SMBPort != 445 {
			writeError(w, domain.NewBadRequestError("Custom SMB ports can be tested after setup"))
			return
		}
		if req.SMBHost == nil {
			writeError(w, domain.NewBadRequestError("SMB host is required for SMB storage"))
			return
		}
		if req.SMBShare == nil {
			writeError(w, domain.NewBadRequestError("SMB share is required for SMB storage"))
			return
		}
		cfg, err = domain.NewSMBStorageConfig(*req.SMBHost, *req.SMBShare, req.SMBPort, req.SMBPath, req.SMBDomain, req.SMBUsername, req.SMBPassword)
	}
	if err != nil {
		writeError(w, err)
		return
	}

	ok, err := h.storageManager.TestAdhocConfig(r.Context(), cfg)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, StorageTestResponse{Success: ok})
}
