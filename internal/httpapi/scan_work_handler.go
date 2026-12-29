package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/library"
)

func (s *server) listScanWorkItems(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	filters, err := scanWorkFilters(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
		return
	}
	page, err := s.library.ListScanWorkItems(r.Context(), filters)
	if err != nil {
		if errors.Is(err, library.ErrInvalidScanWorkFilter) {
			writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
			return
		}
		s.logger.Error("scan work item lookup failed", "scan_id", valueOrZero(filters.ScanID), "source_id", valueOrZero(filters.SourceID), "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to list scan work items")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *server) listJobScanWorkItems(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_job", "Invalid job id")
		return
	}
	filters, err := scanWorkFilters(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
		return
	}
	filters.ScanID = &id
	page, err := s.library.ListScanWorkItems(r.Context(), filters)
	if err != nil {
		if errors.Is(err, library.ErrInvalidScanWorkFilter) {
			writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to list scan work items")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *server) scanWorkSummary(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	filters, err := scanWorkFilters(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
		return
	}
	summary, err := s.library.ScanWorkSummary(r.Context(), filters)
	if err != nil {
		if errors.Is(err, library.ErrInvalidScanWorkFilter) {
			writeError(w, http.StatusBadRequest, "invalid_scan_work_filter", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to summarize scan work items")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *server) getScanWorkItem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, false); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_item", "Invalid scan work item id")
		return
	}
	item, err := s.library.GetScanWorkItem(r.Context(), id)
	if errors.Is(err, library.ErrScanWorkItemNotFound) {
		writeError(w, http.StatusNotFound, "scan_work_item_not_found", "Scan work item not found")
		return
	}
	if err != nil {
		s.logger.Error("scan work item lookup failed", "scan_work_item_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Unable to load scan work item")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *server) updateScanWorkItem(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSession(w, r, true); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_item", "Invalid scan work item id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	item, err := s.library.UpdateScanWorkItem(r.Context(), id, strings.TrimSpace(body.Status))
	if err != nil && (errors.Is(err, library.ErrScanWorkItemNotFound) || strings.Contains(err.Error(), "not found")) {
		writeError(w, http.StatusNotFound, "scan_work_item_not_found", "Scan work item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_scan_work_item", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func scanWorkFilters(r *http.Request) (library.ScanWorkFilters, error) {
	query := r.URL.Query()
	parseID := func(key string) (*int64, error) {
		raw := strings.TrimSpace(query.Get(key))
		if raw == "" {
			return nil, nil
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 {
			return nil, errors.New("invalid " + key)
		}
		return &value, nil
	}
	scanID, err := parseID("scanId")
	if err != nil {
		if query.Get("jobId") != "" {
			scanID, err = parseID("jobId")
		}
		if err != nil {
			return library.ScanWorkFilters{}, err
		}
	}
	sourceID, err := parseID("sourceId")
	if err != nil {
		return library.ScanWorkFilters{}, err
	}
	after := int64(0)
	if raw := strings.TrimSpace(query.Get("after")); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			return library.ScanWorkFilters{}, errors.New("invalid cursor")
		}
	}
	limit := 50
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			return library.ScanWorkFilters{}, errors.New("invalid limit")
		}
	}
	sort := strings.TrimSpace(query.Get("sort"))
	if sort != "" && sort != "id" && sort != "id_asc" && sort != "id_desc" {
		return library.ScanWorkFilters{}, errors.New("invalid sort")
	}
	changeType := query.Get("changeType")
	if changeType == "" {
		changeType = query.Get("change")
	}
	return library.ScanWorkFilters{
		ScanID: scanID, SourceID: sourceID, ChangeType: changeType,
		Reason: query.Get("reason"), Status: query.Get("status"), After: after, Limit: limit, Sort: sort,
	}, nil
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}
