package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"YourQL/pkg/services"
)

func parseVizPageID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func (s *headlessServer) handleListVizPages(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("archived") == "1"
	pages, err := services.ListVizPages(includeArchived)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"viz_pages": pages})
}

func (s *headlessServer) handleGetVizPage(w http.ResponseWriter, r *http.Request) {
	id, err := parseVizPageID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	vp, err := services.GetVizPage(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, vp)
}

type vizPageRefreshRequest struct {
	Parameters map[string]string `json:"parameters"`
}

func (s *headlessServer) handleRefreshVizPage(w http.ResponseWriter, r *http.Request) {
	id, err := parseVizPageID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	var body vizPageRefreshRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	res, err := services.RefreshVizPage(id, body.Parameters, "api", "light")
	if err != nil {
		writeError(w, http.StatusBadRequest, "refresh_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *headlessServer) handleVizPageResult(w http.ResponseWriter, r *http.Request) {
	id, err := parseVizPageID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	payload, err := services.GetLastVizPageResult(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "result_failed", err.Error())
		return
	}
	if payload == nil {
		writeError(w, http.StatusNotFound, "no_result", "no successful run yet")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *headlessServer) handleVizPageDocument(w http.ResponseWriter, r *http.Request) {
	id, err := parseVizPageID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	html, err := services.ExportVizPageHTML(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "document_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(html))
}

func (s *headlessServer) handleVizPageBundle(w http.ResponseWriter, r *http.Request) {
	id, err := parseVizPageID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", err.Error())
		return
	}
	includeData := r.URL.Query().Get("data") != "0"
	raw, err := services.BuildVizPageBundle(id, includeData, false, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "bundle_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=vizpage-bundle.zip")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *headlessServer) handleListAssets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"libraries": services.VizPageRegistry()})
}
