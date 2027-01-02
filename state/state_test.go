package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPathForLinuxUsesXDGStateHome(t *testing.T) {
	got, err := pathFor("linux", "/home/alice", "/tmp/state-home", "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/tmp/state-home", appDirName, "state.json")
	if got != want {
		t.Fatalf("pathFor() = %q, want %q", got, want)
	}
}

func TestPathForLinuxFallsBackToLocalState(t *testing.T) {
	got, err := pathFor("linux", "/home/alice", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/home/alice", ".local", "state", appDirName, "state.json")
	if got != want {
		t.Fatalf("pathFor() = %q, want %q", got, want)
	}
}

func TestPathForDarwinUsesApplicationSupport(t *testing.T) {
	got, err := pathFor("darwin", "/Users/alice", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("/Users/alice", "Library", "Application Support", appDirName, "state.json")
	if got != want {
		t.Fatalf("pathFor() = %q, want %q", got, want)
	}
}

func TestPathForWindowsUsesLocalAppData(t *testing.T) {
	got, err := pathFor("windows", "", "", `C:\Users\alice\AppData\Local`)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(`C:\Users\alice\AppData\Local`, appDirName, "state.json")
	if got != want {
		t.Fatalf("pathFor() = %q, want %q", got, want)
	}
}

func TestLoadMigratesLegacyConfigToState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "")
	root := t.TempDir()
	home := filepath.Join(root, "home")
	configDir := filepath.Join(root, "config")
	legacyPath := filepath.Join(configDir, appDirName, "config.json")
	newPath := filepath.Join(home, ".local", "state", appDirName, "state.json")

	setUserHomeDir(t, home)
	t.Setenv("XDG_CONFIG_HOME", configDir)

	legacy := State{
		AccessToken:   "access",
		RefreshToken:  "refresh",
		TokenExpiry:   time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC),
		LastContextID: 42,
	}
	if err := saveLegacyConfig(legacyPath, legacy); err != nil {
		t.Fatal(err)
	}

	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != legacy {
		t.Fatalf("Load() = %#v, want %#v", got, legacy)
	}

	migrated, err := loadFromPath(newPath)
	if err != nil {
		t.Fatal(err)
	}
	if migrated != legacy {
		t.Fatalf("migrated state = %#v, want %#v", migrated, legacy)
	}
}

func TestLoadReturnsErrorForInvalidLegacyConfig(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "")
	root := t.TempDir()
	home := filepath.Join(root, "home")
	configDir := filepath.Join(root, "config")
	legacyPath := filepath.Join(configDir, appDirName, "config.json")

	setUserHomeDir(t, home)
	t.Setenv("XDG_CONFIG_HOME", configDir)

	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want invalid legacy JSON error")
	}
}

func TestPathForRequiresBaseDirectory(t *testing.T) {
	for goos, want := range map[string]string{
		"linux":   "home directory is not set",
		"darwin":  "home directory is not set",
		"windows": "LOCALAPPDATA is not set",
	} {
		t.Run(goos, func(t *testing.T) {
			path, err := pathFor(goos, "", "", "")
			if err == nil || err.Error() != want {
				t.Fatalf("pathFor() = %q, %v, want error %q", path, err, want)
			}
		})
	}
}

func TestSaveRoundTripsPrivateFile(t *testing.T) {
	setStateHome(t, t.TempDir())
	want := State{
		AccessToken:   "access",
		RefreshToken:  "refresh",
		TokenExpiry:   time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC),
		LastContextID: 42,
	}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Load() = %#v, want %#v", got, want)
	}

	if runtime.GOOS == "windows" {
		return // Windows does not report Unix permission bits.
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("state file mode = %o, want 600 since it holds tokens", got)
	}
}

func TestLoadReturnsEmptyStateOnFirstRun(t *testing.T) {
	setStateHome(t, t.TempDir())
	got, err := Load()
	if err != nil || got != (State{}) {
		t.Fatalf("Load() = %#v, %v, want empty state", got, err)
	}
}

func TestLoadReturnsErrorForInvalidState(t *testing.T) {
	setStateHome(t, t.TempDir())
	if err := Save(State{}); err != nil {
		t.Fatal(err)
	}
	path, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("Load() error = nil, want invalid JSON error")
	}
}

func TestSaveReportsUnusableDirectory(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	setStateHome(t, blocked)
	if err := Save(State{}); err == nil {
		t.Fatal("Save() error = nil, want directory creation error")
	}
}

// setStateHome points every platform's state and legacy config lookup at dir.
func setStateHome(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"HOME", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(name, dir)
	}
}

func saveLegacyConfig(path string, st State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data := []byte("{\n  \"access_token\": \"" + st.AccessToken + "\",\n  \"refresh_token\": \"" + st.RefreshToken + "\",\n  \"token_expiry\": \"" + st.TokenExpiry.Format(time.RFC3339Nano) + "\",\n  \"last_context_id\": 42\n}\n")
	return os.WriteFile(path, data, 0o600)
}

func setUserHomeDir(t *testing.T, home string) {
	t.Helper()
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if err := os.Unsetenv("USERPROFILE"); err != nil {
		t.Fatal(err)
	}
}
