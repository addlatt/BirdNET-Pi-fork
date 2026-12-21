package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	db "github.com/birdnet-pi/birdnet/internal/db/generated"
	"github.com/birdnet-pi/birdnet/internal/locks"
	"github.com/go-chi/chi/v5"
)

// =============================================================================
// Response Types
// =============================================================================

// RecordingDateResponse represents a date with recordings.
type RecordingDateResponse struct {
	Date string `json:"date"`
}

// ListRecordingDatesResponse is the response for listing recording dates.
type ListRecordingDatesResponse struct {
	Dates []string `json:"dates"`
	Total int      `json:"total"`
}

// RecordingSpeciesResponse represents a species with recording info.
type RecordingSpeciesResponse struct {
	SciName        string  `json:"sci_name"`
	ComName        string  `json:"com_name"`
	DetectionCount int64   `json:"detection_count"`
	MaxConfidence  float64 `json:"max_confidence"`
	LastSeen       string  `json:"last_seen,omitempty"`
}

// ListRecordingSpeciesResponse is the response for listing species with recordings.
type ListRecordingSpeciesResponse struct {
	Species []RecordingSpeciesResponse `json:"species"`
	Total   int                        `json:"total"`
}

// RecordingFile represents a single audio recording file.
type RecordingFile struct {
	Date         string  `json:"date"`
	Time         string  `json:"time"`
	SciName      string  `json:"sci_name"`
	ComName      string  `json:"com_name"`
	Confidence   float64 `json:"confidence"`
	FileName     string  `json:"file_name"`
	AudioURL     string  `json:"audio_url"`
	SpectroURL   string  `json:"spectrogram_url"`
	IsLocked     bool    `json:"is_locked"`
	IsShifted    bool    `json:"is_shifted"`
	ShiftedURL   string  `json:"shifted_url,omitempty"`
}

// ListRecordingFilesResponse is the response for listing recording files.
type ListRecordingFilesResponse struct {
	Files []RecordingFile `json:"files"`
	Total int             `json:"total"`
	Page  int             `json:"page"`
	Limit int             `json:"limit"`
}

// ChangeIdentificationRequest is the body for changing a detection's species.
type ChangeIdentificationRequest struct {
	NewSpecies string `json:"new_species"`
}

// ExclusionListResponse is the response for the exclusion list.
type ExclusionListResponse struct {
	Exclusions []string `json:"exclusions"`
	Total      int      `json:"total"`
}

// =============================================================================
// Handler Functions
// =============================================================================

// ListRecordingDates handles GET /api/recordings/dates requests.
// Returns a list of dates that have recordings (sorted DESC).
func (h *Handlers) ListRecordingDates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	limit := parseIntParam(r.URL.Query().Get("limit"), 365)
	if limit > 1000 {
		limit = 1000
	}

	dates, err := h.db.Queries.GetDetectionDates(ctx, db.GetDetectionDatesParams{
		Limit:  int64(limit),
		Offset: 0,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to fetch recording dates")
		return
	}

	// Filter to only dates that have actual files on disk
	validDates := make([]string, 0, len(dates))
	extractedDir := filepath.Join(h.birdsongsDir, "Extracted", "By_Date")
	for _, date := range dates {
		// Extract date portion (handle "2026-01-13T00:00:00Z" -> "2026-01-13")
		dateStr := date
		if idx := strings.Index(dateStr, "T"); idx > 0 {
			dateStr = dateStr[:idx]
		}
		datePath := filepath.Join(extractedDir, dateStr)
		if info, err := os.Stat(datePath); err == nil && info.IsDir() {
			validDates = append(validDates, dateStr)
		}
	}

	if validDates == nil {
		validDates = []string{}
	}

	writeJSON(w, http.StatusOK, ListRecordingDatesResponse{
		Dates: validDates,
		Total: len(validDates),
	})
}

// ListRecordingSpecies handles GET /api/recordings/species requests.
// Returns species list with sorting options.
// Query params:
//   - sort: alphabetical|occurrences|confidence|date (default: alphabetical)
//   - date: optional date filter (YYYY-MM-DD)
func (h *Handlers) ListRecordingSpecies(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	sort := r.URL.Query().Get("sort")
	if sort == "" {
		sort = "alphabetical"
	}
	date := r.URL.Query().Get("date")

	response := ListRecordingSpeciesResponse{
		Species: []RecordingSpeciesResponse{},
		Total:   0,
	}

	if date != "" {
		// Get species for a specific date
		species, err := h.db.Queries.ListSpeciesWithStatsByDate(ctx, date)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to fetch species")
			return
		}
		for _, s := range species {
			response.Species = append(response.Species, RecordingSpeciesResponse{
				SciName:        s.SciName,
				ComName:        s.ComName,
				DetectionCount: s.DetectionCount,
				MaxConfidence:  toFloat64(s.MaxConfidence),
				LastSeen:       s.LastSeen,
			})
		}
	} else {
		// Get all species based on sort order
		switch sort {
		case "occurrences":
			species, err := h.db.Queries.ListSpeciesWithStatsByOccurrences(ctx)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Failed to fetch species")
				return
			}
			for _, s := range species {
				response.Species = append(response.Species, RecordingSpeciesResponse{
					SciName:        s.SciName,
					ComName:        s.ComName,
					DetectionCount: s.DetectionCount,
					MaxConfidence:  toFloat64(s.MaxConfidence),
					LastSeen:       toStringFromInterface(s.LastSeen),
				})
			}
		case "confidence":
			species, err := h.db.Queries.ListSpeciesWithStatsByConfidence(ctx)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Failed to fetch species")
				return
			}
			for _, s := range species {
				response.Species = append(response.Species, RecordingSpeciesResponse{
					SciName:        s.SciName,
					ComName:        s.ComName,
					DetectionCount: s.DetectionCount,
					MaxConfidence:  toFloat64(s.MaxConfidence),
					LastSeen:       toStringFromInterface(s.LastSeen),
				})
			}
		case "date":
			species, err := h.db.Queries.ListSpeciesWithStatsByDate2(ctx)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Failed to fetch species")
				return
			}
			for _, s := range species {
				response.Species = append(response.Species, RecordingSpeciesResponse{
					SciName:        s.SciName,
					ComName:        s.ComName,
					DetectionCount: s.DetectionCount,
					MaxConfidence:  toFloat64(s.MaxConfidence),
					LastSeen:       toStringFromInterface(s.LastSeen),
				})
			}
		default: // alphabetical
			species, err := h.db.Queries.ListSpeciesWithStats(ctx)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "Failed to fetch species")
				return
			}
			for _, s := range species {
				response.Species = append(response.Species, RecordingSpeciesResponse{
					SciName:        s.SciName,
					ComName:        s.ComName,
					DetectionCount: s.DetectionCount,
					MaxConfidence:  toFloat64(s.MaxConfidence),
					LastSeen:       toStringFromInterface(s.LastSeen),
				})
			}
		}
	}

	response.Total = len(response.Species)
	writeJSON(w, http.StatusOK, response)
}

// ListRecordingsByDate handles GET /api/recordings/by-date/{date} requests.
// Returns species detected on a specific date.
func (h *Handlers) ListRecordingsByDate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	date := chi.URLParam(r, "date")
	if date == "" {
		writeError(w, http.StatusBadRequest, "Date is required")
		return
	}

	species, err := h.db.Queries.ListSpeciesWithStatsByDate(ctx, date)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to fetch species for date")
		return
	}

	// Filter to species that have files on disk
	extractedDir := filepath.Join(h.birdsongsDir, "Extracted", "By_Date", date)
	validSpecies := make([]RecordingSpeciesResponse, 0, len(species))

	for _, s := range species {
		dirName := strings.ReplaceAll(s.ComName, " ", "_")
		dirName = strings.ReplaceAll(dirName, "'", "")
		speciesPath := filepath.Join(extractedDir, dirName)
		if info, err := os.Stat(speciesPath); err == nil && info.IsDir() {
			validSpecies = append(validSpecies, RecordingSpeciesResponse{
				SciName:        s.SciName,
				ComName:        s.ComName,
				DetectionCount: s.DetectionCount,
				MaxConfidence:  toFloat64(s.MaxConfidence),
				LastSeen:       s.LastSeen,
			})
		}
	}

	writeJSON(w, http.StatusOK, ListRecordingSpeciesResponse{
		Species: validSpecies,
		Total:   len(validSpecies),
	})
}

// ListRecordingsBySpecies handles GET /api/recordings/by-species/{name} requests.
// Returns audio files for a specific species.
// Query params:
//   - date: optional date filter (YYYY-MM-DD)
//   - sort: date|confidence (default: date)
//   - only_locked: true|false - filter to only locked files
//   - limit: max files to return (default: 40)
//   - page: page number (default: 1)
func (h *Handlers) ListRecordingsBySpecies(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	name := chi.URLParam(r, "name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "Species name is required")
		return
	}

	date := r.URL.Query().Get("date")
	sort := r.URL.Query().Get("sort")
	if sort == "" {
		sort = "date"
	}
	onlyLocked := r.URL.Query().Get("only_locked") == "true"
	limit := parseIntParam(r.URL.Query().Get("limit"), 40)
	page := parseIntParam(r.URL.Query().Get("page"), 1)

	if limit > 200 {
		limit = 200
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * limit

	// Get detections from database
	var detections []db.Detection
	var err error

	if date != "" {
		// Filtered by date and species
		detections, err = h.db.Queries.ListDetectionsBySpeciesAndDate(ctx, db.ListDetectionsBySpeciesAndDateParams{
			SciName: name,
			ComName: name,
			Date:    date,
			Limit:   int64(limit + offset + 100), // Get extra for filtering
			Offset:  0,
		})
	} else {
		// All detections for species
		detections, err = h.db.Queries.ListDetectionsBySpecies(ctx, db.ListDetectionsBySpeciesParams{
			SciName: name,
			ComName: name,
			Limit:   int64(limit + offset + 100), // Get extra for filtering
			Offset:  0,
		})
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to fetch recordings")
		return
	}

	// Load exclusion list
	exclusions, err := locks.Load(h.dataDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Build response
	files := make([]RecordingFile, 0, len(detections))
	extractedDir := filepath.Join(h.birdsongsDir, "Extracted", "By_Date")
	shiftedDir := filepath.Join(extractedDir, "shifted")

	for _, d := range detections {
		comNameDir := strings.ReplaceAll(d.ComName, " ", "_")
		comNameDir = strings.ReplaceAll(comNameDir, "'", "")

		// Extract date portion (handle "2026-01-13T00:00:00Z" -> "2026-01-13")
		dateStr := d.Date
		if idx := strings.Index(dateStr, "T"); idx > 0 {
			dateStr = dateStr[:idx]
		}

		// Check if audio file exists on disk
		audioPath := filepath.Join(extractedDir, dateStr, comNameDir, d.FileName)
		if _, err := os.Stat(audioPath); os.IsNotExist(err) {
			continue // Skip if file doesn't exist
		}

		// Build file path for exclusion check
		filePath := dateStr + "/" + comNameDir + "/" + d.FileName
		isLocked := exclusions[filePath]

		if onlyLocked && !isLocked {
			continue // Skip if filtering by locked only
		}

		// Check if shifted version exists
		shiftedPath := filepath.Join(shiftedDir, dateStr, comNameDir, d.FileName)
		isShifted := fileExists(shiftedPath)

		// Build URLs
		audioURL := "/By_Date/" + dateStr + "/" + comNameDir + "/" + url.PathEscape(d.FileName)
		spectroURL := audioURL + ".png"
		shiftedURL := ""
		if isShifted {
			shiftedURL = "/By_Date/shifted/" + dateStr + "/" + comNameDir + "/" + url.PathEscape(d.FileName)
		}

		files = append(files, RecordingFile{
			Date:         dateStr,
			Time:         d.Time,
			SciName:      d.SciName,
			ComName:      d.ComName,
			Confidence:   d.Confidence.Float64,
			FileName:     d.FileName,
			AudioURL:     audioURL,
			SpectroURL:   spectroURL,
			IsLocked:     isLocked,
			IsShifted:    isShifted,
			ShiftedURL:   shiftedURL,
		})
	}

	// Apply pagination
	total := len(files)
	if offset > len(files) {
		files = []RecordingFile{}
	} else {
		end := offset + limit
		if end > len(files) {
			end = len(files)
		}
		files = files[offset:end]
	}

	writeJSON(w, http.StatusOK, ListRecordingFilesResponse{
		Files: files,
		Total: total,
		Page:  page,
		Limit: limit,
	})
}

// recording locates a detection's files. Everything comes from the database,
// found by the unique file name, so requests cannot name arbitrary paths.
type recording struct {
	date, comName, fileName string
}

// relPath is relative to By_Date, as used in URLs and the lock list.
func (rec recording) relPath() string {
	return rec.date + "/" + sanitizeForFilesystem(rec.comName) + "/" + rec.fileName
}

func (h *Handlers) byDateDir() string {
	return filepath.Join(h.birdsongsDir, "Extracted", "By_Date")
}

// audioPath and shiftedPath return where a recording's files are stored. The
// spectrogram is the audio path plus ".png".
func (h *Handlers) audioPath(rec recording) string {
	return filepath.Join(h.byDateDir(), rec.relPath())
}

func (h *Handlers) shiftedPath(rec recording) string {
	return filepath.Join(h.byDateDir(), "shifted", rec.relPath())
}

// findRecording looks up a recording by file name.
func (h *Handlers) findRecording(ctx context.Context, fileName string) (recording, error) {
	rec := recording{fileName: fileName}
	// CAST keeps the driver from turning the date into a timestamp
	err := h.db.Conn().QueryRowContext(ctx,
		`SELECT CAST(Date AS TEXT), Com_Name FROM detections WHERE File_Name = ? LIMIT 1`, fileName,
	).Scan(&rec.date, &rec.comName)
	return rec, err
}

// recordingFromURL finds the recording named in the request, or writes an error.
func (h *Handlers) recordingFromURL(w http.ResponseWriter, r *http.Request) (recording, bool) {
	fileName := chi.URLParam(r, "filename")
	if decoded, err := url.PathUnescape(fileName); err == nil {
		fileName = decoded
	}
	rec, err := h.findRecording(r.Context(), fileName)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Recording not found: "+fileName)
		return rec, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Database error: "+err.Error())
		return rec, false
	}
	return rec, true
}

// removeFiles deletes a recording's audio, spectrogram and shifted copy.
func (h *Handlers) removeFiles(rec recording) (removed int, err error) {
	audio, shifted := h.audioPath(rec), h.shiftedPath(rec)
	for _, path := range []string{audio, audio + ".png", shifted} {
		removeErr := os.Remove(path)
		if removeErr == nil {
			removed++
		} else if !os.IsNotExist(removeErr) {
			err = errors.Join(err, removeErr)
		}
	}
	return removed, err
}

// DeleteRecording handles POST /api/recordings/{date}/{species}/{filename}/delete requests.
// Deletes a recording's files and its database entry.
func (h *Handlers) DeleteRecording(w http.ResponseWriter, r *http.Request) {
	rec, ok := h.recordingFromURL(w, r)
	if !ok {
		return
	}
	if _, err := h.removeFiles(rec); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete recording: "+err.Error())
		return
	}
	if err := h.db.Writer.DeleteDetectionByFileName(r.Context(), rec.fileName); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete detection: "+err.Error())
		return
	}
	if err := locks.Set(h.dataDir, rec.relPath(), false); err != nil {
		log.Printf("Failed to unlock deleted recording: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ChangeRecordingIdentification handles POST /api/recordings/{date}/{species}/{filename}/change requests.
// Changes the species identification of a recording.
func (h *Handlers) ChangeRecordingIdentification(w http.ResponseWriter, r *http.Request) {
	var req ChangeIdentificationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	rec, ok := h.recordingFromURL(w, r)
	if !ok {
		return
	}
	if _, status, err := h.reclassify(r.Context(), rec, req.NewSpecies); err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ToggleRecordingLock handles POST /api/recordings/{date}/{species}/{filename}/lock requests.
// Toggles whether a recording is protected from automatic cleanup.
func (h *Handlers) ToggleRecordingLock(w http.ResponseWriter, r *http.Request) {
	rec, ok := h.recordingFromURL(w, r)
	if !ok {
		return
	}
	list, err := locks.Load(h.dataDir)
	if err == nil {
		err = locks.Set(h.dataDir, rec.relPath(), !list[rec.relPath()])
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save lock: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":    "ok",
		"is_locked": !list[rec.relPath()],
	})
}

// ToggleRecordingShift handles POST /api/recordings/{date}/{species}/{filename}/shift requests.
// Creates or removes a frequency-shifted version of the recording.
func (h *Handlers) ToggleRecordingShift(w http.ResponseWriter, r *http.Request) {
	rec, ok := h.recordingFromURL(w, r)
	if !ok {
		return
	}
	sourcePath, shiftedPath := h.audioPath(rec), h.shiftedPath(rec)
	shiftedDir := filepath.Dir(shiftedPath)

	// Check if shifted version exists
	isShifted := fileExists(shiftedPath)

	if isShifted {
		// Remove shifted version
		if err := os.Remove(shiftedPath); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to remove shifted file: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":     "ok",
			"is_shifted": false,
		})
		return
	}

	// Create shifted version
	// First, ensure directory exists
	if err := os.MkdirAll(shiftedDir, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create shifted directory: "+err.Error())
		return
	}

	// Load config to get shift settings
	cfg := h.configMgr.Get()
	freqshiftTool := cfg.FreqshiftTool
	if freqshiftTool == "" {
		freqshiftTool = "sox"
	}

	var cmd *exec.Cmd
	if freqshiftTool == "ffmpeg" {
		// Use ffmpeg for frequency shifting
		lo := cfg.FreqshiftLo
		hi := cfg.FreqshiftHi
		if lo == 0 {
			lo = 1
		}
		if hi == 0 {
			hi = 2
		}
		filter := "rubberband=pitch=" + strconv.Itoa(lo) + "/" + strconv.Itoa(hi)
		cmd = exec.Command("ffmpeg", "-y", "-i", sourcePath, "-af", filter, shiftedPath)
	} else {
		// Use sox for frequency shifting
		pitch := cfg.FreqshiftPitch
		if pitch == 0 {
			pitch = -500
		}
		cmd = exec.Command("sox", sourcePath, shiftedPath, "pitch", "-q", strconv.Itoa(pitch))
	}

	if output, err := cmd.CombinedOutput(); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to create shifted file: "+string(output))
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":      "ok",
		"is_shifted":  true,
		"shifted_url": "/By_Date/shifted/" + rec.date + "/" + sanitizeForFilesystem(rec.comName) + "/" + url.PathEscape(rec.fileName),
	})
}

// GetExclusionList handles GET /api/recordings/exclusions requests.
// Returns the list of files excluded from purge.
func (h *Handlers) GetExclusionList(w http.ResponseWriter, r *http.Request) {
	list, err := locks.Load(h.dataDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	exclusions := make([]string, 0, len(list))
	for path := range list {
		exclusions = append(exclusions, path)
	}
	sort.Strings(exclusions)

	writeJSON(w, http.StatusOK, ExclusionListResponse{
		Exclusions: exclusions,
		Total:      len(exclusions),
	})
}

// =============================================================================
// Helper Functions
// =============================================================================

// fileExists checks if a file exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// toStringFromInterface safely converts interface{} to string.
func toStringFromInterface(v interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case []byte:
		return string(val)
	default:
		return ""
	}
}
