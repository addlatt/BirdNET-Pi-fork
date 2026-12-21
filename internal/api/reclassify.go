package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdnet-pi/birdnet/internal/locks"
)

// ReclassifyRequest represents a request to change a detection's identification.
type ReclassifyRequest struct {
	FileName       string `json:"file_name"`        // Original filename (e.g., "Mésange_charbonnière-78-2024-05-02-birdnet-RTSP_1-18:14:08.mp3")
	NewIdentity    string `json:"new_identity"`     // New species in format "Sci_Name_Common Name" (e.g., "Parus major_Great Tit")
}

// ReclassifyResponse represents the response from a reclassification.
type ReclassifyResponse struct {
	Success        bool   `json:"success"`
	Message        string `json:"message"`
	OldCommonName  string `json:"old_common_name,omitempty"`
	NewCommonName  string `json:"new_common_name,omitempty"`
	NewFileName    string `json:"new_file_name,omitempty"`
}

// ReclassifyDetection handles POST /api/detections/reclassify requests.
// This replaces the birdnet_changeidentification.sh script.
func (h *Handlers) ReclassifyDetection(w http.ResponseWriter, r *http.Request) {
	var req ReclassifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	rec, err := h.findRecording(r.Context(), req.FileName)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Detection not found: "+req.FileName)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Database error: "+err.Error())
		return
	}
	updated, status, err := h.reclassify(r.Context(), rec, req.NewIdentity)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ReclassifyResponse{
		Success:       true,
		Message:       "Detection reclassified successfully",
		OldCommonName: rec.comName,
		NewCommonName: updated.comName,
		NewFileName:   updated.fileName,
	})
}

// reclassify changes a recording to another species: it renames the files,
// updates the database and keeps any lock. newIdentity is a model label,
// "Scientific Name_Common Name". On failure it returns an HTTP status, with
// the files back where they were.
func (h *Handlers) reclassify(ctx context.Context, rec recording, newIdentity string) (recording, int, error) {
	sciName, comName, ok := strings.Cut(newIdentity, "_")
	if !ok || !h.isValidSpecies(h.labelsPath(), newIdentity) {
		return rec, http.StatusBadRequest, fmt.Errorf("unknown species: %q", newIdentity)
	}
	if comName == rec.comName {
		return rec, http.StatusBadRequest, fmt.Errorf("this is already identified as %s", comName)
	}
	updated := recording{
		date:     rec.date,
		comName:  comName,
		fileName: strings.Replace(rec.fileName, sanitizeForFilesystem(rec.comName), sanitizeForFilesystem(comName), 1),
	}

	from, to := h.audioPath(rec), h.audioPath(updated)
	if !fileExists(from) {
		return rec, http.StatusNotFound, fmt.Errorf("the audio for this recording no longer exists")
	}
	if fileExists(to) {
		return rec, http.StatusConflict, fmt.Errorf("a %s recording already exists for that moment", comName)
	}

	moves := [][2]string{{from, to}, {from + ".png", to + ".png"}, {h.shiftedPath(rec), h.shiftedPath(updated)}}
	var done [][2]string
	undo := func() {
		for _, m := range done {
			if err := os.Rename(m[1], m[0]); err != nil {
				log.Printf("Failed to restore %s: %v", m[0], err)
			}
		}
	}
	for _, m := range moves {
		if !fileExists(m[0]) {
			continue
		}
		err := os.MkdirAll(filepath.Dir(m[1]), 0755)
		if err == nil {
			err = os.Rename(m[0], m[1])
		}
		if err != nil {
			undo()
			return rec, http.StatusInternalServerError, fmt.Errorf("failed to move files: %w", err)
		}
		done = append(done, m)
	}

	// Confidence 0 marks a manual identification
	if _, err := h.db.WriteConn().ExecContext(ctx,
		`UPDATE detections SET Sci_Name = ?, Com_Name = ?, Confidence = 0, File_Name = ? WHERE File_Name = ?`,
		sciName, comName, updated.fileName, rec.fileName,
	); err != nil {
		undo()
		return rec, http.StatusInternalServerError, fmt.Errorf("failed to update database: %w", err)
	}

	if err := locks.Rename(h.dataDir, rec.relPath(), updated.relPath()); err != nil {
		log.Printf("Failed to carry over lock: %v", err)
	}
	for _, m := range done {
		os.Remove(filepath.Dir(m[0])) // only succeeds when empty
	}
	return updated, http.StatusOK, nil
}

// labelsPath returns the model's species list, next to the data directory.
func (h *Handlers) labelsPath() string {
	return filepath.Join(filepath.Dir(h.dataDir), "model", "labels.txt")
}

// GetModelLabels handles GET /api/labels/model requests.
// Returns all available species from the model's labels.txt file.
func (h *Handlers) GetModelLabels(w http.ResponseWriter, r *http.Request) {
	file, err := os.Open(h.labelsPath())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to open labels file: "+err.Error())
		return
	}
	defer file.Close()

	var labels []map[string]string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		// Format: "Scientific Name_Common Name"
		parts := strings.SplitN(line, "_", 2)
		if len(parts) == 2 {
			labels = append(labels, map[string]string{
				"scientific_name": parts[0],
				"common_name":     parts[1],
				"full":            line,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to read labels file: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"labels": labels,
		"count":  len(labels),
	})
}

// isValidSpecies checks if a species exists in the labels file.
func (h *Handlers) isValidSpecies(labelsPath, species string) bool {
	file, err := os.Open(labelsPath)
	if err != nil {
		return false
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) == species {
			return true
		}
	}
	return false
}

// sanitizeForFilesystem converts a species name for filesystem use.
func sanitizeForFilesystem(name string) string {
	// Replace spaces with underscores and remove quotes
	result := strings.ReplaceAll(name, " ", "_")
	result = strings.ReplaceAll(result, "'", "")
	return result
}
