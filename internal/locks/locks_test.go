package locks

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func check(t *testing.T, dir string, want ...string) {
	t.Helper()
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{}
	for _, w := range want {
		expected[w] = true
	}
	if !reflect.DeepEqual(got, expected) {
		t.Errorf("got %v, want %v", got, expected)
	}
}

func TestSetAndRename(t *testing.T) {
	dir := t.TempDir()
	check(t, dir)
	for _, r := range []string{"a.mp3", "b.mp3"} {
		if err := Set(dir, r, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := Rename(dir, "a.mp3", "c.mp3"); err != nil {
		t.Fatal(err)
	}
	if err := Rename(dir, "unlocked.mp3", "x.mp3"); err != nil {
		t.Fatal(err)
	}
	check(t, dir, "b.mp3", "c.mp3")
	if err := Set(dir, "b.mp3", false); err != nil {
		t.Fatal(err)
	}
	check(t, dir, "c.mp3")
}

func TestMigrateOldList(t *testing.T) {
	scripts, data := t.TempDir(), t.TempDir()
	old := filepath.Join(scripts, fileName)
	os.WriteFile(old, []byte("##start\na.mp3\na.mp3.png\n##end\n"), 0644)
	for i := 0; i < 2; i++ { // the second run has nothing to do
		if err := Migrate(scripts, data); err != nil {
			t.Fatal(err)
		}
		check(t, data, "a.mp3")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("old list still there")
	}
}

func TestDamagedListIsAnError(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, fileName), []byte(""), 0644)
	if _, err := Load(dir); err == nil {
		t.Error("expected an error")
	}
	if err := Set(dir, "a.mp3", true); err == nil {
		t.Error("expected an error")
	}
}
