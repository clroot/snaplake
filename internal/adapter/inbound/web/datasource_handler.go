package web

import (
	"net/http"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// DatasourceHandler handles /api/datasources/* endpoints.
type DatasourceHandler struct {
	registerUseCase   port.RegisterDatasourceUseCase
	updateUseCase     port.UpdateDatasourceUseCase
	deleteUseCase     port.DeleteDatasourceUseCase
	getUseCase        port.GetDatasourceUseCase
	testConnUseCase   port.TestDatasourceConnectionUseCase
	listTablesUseCase port.ListDatasourceTablesUseCase
}

// NewDatasourceHandler creates a DatasourceHandler.
func NewDatasourceHandler(
	registerUseCase port.RegisterDatasourceUseCase,
	updateUseCase port.UpdateDatasourceUseCase,
	deleteUseCase port.DeleteDatasourceUseCase,
	getUseCase port.GetDatasourceUseCase,
	testConnUseCase port.TestDatasourceConnectionUseCase,
	listTablesUseCase port.ListDatasourceTablesUseCase,
) *DatasourceHandler {
	return &DatasourceHandler{
		registerUseCase:   registerUseCase,
		updateUseCase:     updateUseCase,
		deleteUseCase:     deleteUseCase,
		getUseCase:        getUseCase,
		testConnUseCase:   testConnUseCase,
		listTablesUseCase: listTablesUseCase,
	}
}

// GetAll handles GET /api/datasources.
func (h *DatasourceHandler) GetAll(w http.ResponseWriter, r *http.Request) {
	list, err := h.getUseCase.GetAll(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	resp := make([]DatasourceResponse, len(list))
	for i, ds := range list {
		resp[i] = toDatasourceResponse(ds)
	}
	writeJSON(w, http.StatusOK, resp)
}

// GetByID handles GET /api/datasources/{id}.
func (h *DatasourceHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	ds, err := h.getUseCase.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDatasourceResponse(ds))
}

// Register handles POST /api/datasources.
func (h *DatasourceHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req RegisterDatasourceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	dbType, err := domain.ParseDatabaseType(req.Type)
	if err != nil {
		writeError(w, err)
		return
	}
	policy, err := domain.NewRetentionPolicy(defaultInt(req.RetentionDaily, 0), defaultInt(req.RetentionMonthly, 0))
	if err != nil {
		writeError(w, err)
		return
	}

	ds, err := h.registerUseCase.Register(r.Context(), port.RegisterDatasourceCommand{
		Name:            req.Name,
		Type:            dbType,
		Host:            req.Host,
		Port:            req.Port,
		Database:        req.Database,
		Username:        req.Username,
		Password:        req.Password,
		Schemas:         req.Schemas,
		CronExpression:  req.CronExpression,
		RetentionPolicy: policy,
		IncludedTables:  req.IncludedTables,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDatasourceResponse(ds))
}

// Update handles PUT /api/datasources/{id}.
func (h *DatasourceHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	var req UpdateDatasourceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := req.Validate(); err != nil {
		writeError(w, err)
		return
	}

	dbType, err := domain.ParseDatabaseType(req.Type)
	if err != nil {
		writeError(w, err)
		return
	}
	policy, err := domain.NewRetentionPolicy(defaultInt(req.RetentionDaily, 0), defaultInt(req.RetentionMonthly, 0))
	if err != nil {
		writeError(w, err)
		return
	}

	ds, err := h.updateUseCase.Update(r.Context(), id, port.UpdateDatasourceCommand{
		Name:            req.Name,
		Type:            dbType,
		Host:            req.Host,
		Port:            req.Port,
		Database:        req.Database,
		Username:        req.Username,
		Password:        req.Password,
		Schemas:         req.Schemas,
		CronExpression:  req.CronExpression,
		RetentionPolicy: policy,
		IncludedTables:  req.IncludedTables,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDatasourceResponse(ds))
}

// Delete handles DELETE /api/datasources/{id}.
func (h *DatasourceHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	if err := h.deleteUseCase.Delete(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestConnection handles POST /api/datasources/{id}/test.
func (h *DatasourceHandler) TestConnection(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	res, err := h.testConnUseCase.Test(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ConnectionTestResponse{
		Success: res.Success,
		Message: res.Message,
	})
}

// ListTables handles GET /api/datasources/{id}/tables.
func (h *DatasourceHandler) ListTables(w http.ResponseWriter, r *http.Request) {
	id := domain.DatasourceID(r.PathValue("id"))
	tables, err := h.listTablesUseCase.ListTables(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	if tables == nil {
		tables = map[string][]string{}
	}
	writeJSON(w, http.StatusOK, tables)
}
