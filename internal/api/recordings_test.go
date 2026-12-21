package api

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdnet-pi/birdnet/internal/db"
	"github.com/birdnet-pi/birdnet/internal/locks"
	"github.com/go-chi/chi/v5"
)

const (
	hawkFile = "Coopers_Hawk-73-2026-01-21-birdnet-12:07:11.mp3"
	hawkPath = "2026-01-21/Coopers_Hawk/" + hawkFile
	wrenPath = "2026-01-21/Carolina_Wren/Carolina_Wren-73-2026-01-21-birdnet-12:07:11.mp3"
)

type recordingEnv struct {
	*testing.T
	h      *Handlers
	byDate string
}

// newRecordingEnv sets up a real database and one Cooper's Hawk recording.
func newRecordingEnv(t *testing.T) recordingEnv {
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "db", "birds.db")
	env := recordingEnv{t, nil, filepath.Join(root, "BirdSongs", "Extracted", "By_Date")}
	env.write(dbPath, "")
	env.write(filepath.Join(root, "model", "labels.txt"), "Accipiter cooperii_Cooper's Hawk\nThryothorus ludovicianus_Carolina Wren\n")
	for _, suffix := range []string{"", ".png"} {
		env.write(filepath.Join(env.byDate, hawkPath+suffix), "x")
	}
	setup, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer setup.Close()
	if _, err := setup.Exec(`CREATE TABLE detections (Date DATE, Time TIME, Sci_Name TEXT, Com_Name TEXT, Confidence REAL, File_Name TEXT);
		INSERT INTO detections VALUES ('2026-01-21','12:07:11','Accipiter cooperii','Cooper''s Hawk',0.73,'` + hawkFile + `')`); err != nil {
		t.Fatal(err)
	}
	database, err := db.New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	env.h = &Handlers{db: database, dataDir: filepath.Join(root, "data"), birdsongsDir: filepath.Join(root, "BirdSongs")}
	return env
}

func (e recordingEnv) write(path, content string) {
	e.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		e.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		e.Fatal(err)
	}
}

// post sends a request the way the web page does, naming the species by its
// scientific name.
func (e recordingEnv) post(action, file, body string, want int) {
	e.Helper()
	r := chi.NewRouter()
	r.Post("/recordings/{date}/{species}/{filename}/delete", e.h.DeleteRecording)
	r.Post("/recordings/{date}/{species}/{filename}/change", e.h.ChangeRecordingIdentification)
	r.Post("/recordings/{date}/{species}/{filename}/lock", e.h.ToggleRecordingLock)
	w := httptest.NewRecorder()
	target := "/recordings/2026-01-21/Accipiter%20cooperii/" + strings.ReplaceAll(url.QueryEscape(file), "+", "%20") + "/" + action
	r.ServeHTTP(w, httptest.NewRequest("POST", target, strings.NewReader(body)))
	if w.Code != want {
		e.Errorf("%s: got %d %s, want %d", action, w.Code, w.Body, want)
	}
}

func (e recordingEnv) exists(path string, want bool) {
	e.Helper()
	if fileExists(filepath.Join(e.byDate, path)) != want {
		e.Errorf("%s: exists should be %v", path, want)
	}
}

func (e recordingEnv) row() (species, file string, count int) {
	e.Helper()
	if err := e.h.db.Conn().QueryRow(`SELECT COALESCE(MAX(Sci_Name),''), COALESCE(MAX(File_Name),''), COUNT(*) FROM detections`).Scan(&species, &file, &count); err != nil {
		e.Fatal(err)
	}
	return
}

func (e recordingEnv) locked(path string) bool {
	e.Helper()
	list, err := locks.Load(e.h.dataDir)
	if err != nil {
		e.Fatal(err)
	}
	return list[path]
}

func TestLockChangeAndDeleteRecording(t *testing.T) {
	e := newRecordingEnv(t)
	e.post("lock", hawkFile, "", http.StatusOK)
	if !e.locked(hawkPath) {
		t.Error("recording not locked under its folder path")
	}

	e.post("change", hawkFile, `{"new_species":"Thryothorus ludovicianus_Carolina Wren"}`, http.StatusOK)
	for _, suffix := range []string{"", ".png"} {
		e.exists(hawkPath+suffix, false)
		e.exists(wrenPath+suffix, true)
	}
	if sci, file, _ := e.row(); sci != "Thryothorus ludovicianus" || file != filepath.Base(wrenPath) {
		t.Errorf("database has %s %s", sci, file)
	}
	if e.locked(hawkPath) || !e.locked(wrenPath) {
		t.Error("lock did not follow the recording")
	}

	e.post("delete", filepath.Base(wrenPath), "", http.StatusOK)
	e.exists(wrenPath, false)
	e.exists(wrenPath+".png", false)
	if _, _, n := e.row(); n != 0 || e.locked(wrenPath) {
		t.Error("detection or lock left behind")
	}
}

func TestRejectedChangesLeaveEverythingAlone(t *testing.T) {
	e := newRecordingEnv(t)
	e.post("change", hawkFile, `{"new_species":"Not a_Bird"}`, http.StatusBadRequest)
	e.post("change", hawkFile, `{"new_species":"Accipiter cooperii_Cooper's Hawk"}`, http.StatusBadRequest)
	e.post("delete", "../../secret", "", http.StatusNotFound)

	// A failed database update must put the files back
	if _, err := e.h.db.WriteConn().Exec(`CREATE TRIGGER t BEFORE UPDATE ON detections BEGIN SELECT RAISE(ABORT,'no'); END`); err != nil {
		t.Fatal(err)
	}
	e.post("change", hawkFile, `{"new_species":"Thryothorus ludovicianus_Carolina Wren"}`, http.StatusInternalServerError)
	e.exists(hawkPath, true)
	e.exists(hawkPath+".png", true)
	e.exists(wrenPath, false)
}
