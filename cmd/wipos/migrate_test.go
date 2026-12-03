package main

import (
	"os"
	"path/filepath"
	"testing"

	"wipos/internal/config"
)

// setupMigration makes a temp working directory and chdirs there for the
// duration: the migration moves paths relative to the working directory by
// design, so the config is used as written — relative to the temp dir.
func setupMigration(t *testing.T, cfg config.Config) config.Config {
	t.Helper()
	t.Chdir(t.TempDir())
	return cfg
}

func TestMigrateOutputsMovesLegacyFiles(t *testing.T) {
	cfg := setupMigration(t, config.DefaultConfig())
	for name, body := range map[string]string{
		"results.txt":      "date\tq\t1\n",
		"done.lst":         "query one\n",
		"failed.lst":       "query two\n",
		"short.lst":        "query three\n",
		"trademarks.tsv":   "row\n",
		"trademarks.tsv.1": "row part\n",
		"trademarks.tsv.2": "row part 2\n",
	} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join("data", ".ckpt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("data", ".ckpt", "state.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrateOutputs(cfg)

	// Everything moved into place, sidecars and checkpoints included.
	for _, p := range []string{
		cfg.ResultsFile, cfg.DoneFile, cfg.FailedFile, cfg.ShortFile,
		cfg.RowsFile,
		filepath.Join(filepath.Dir(cfg.RowsFile), "trademarks.tsv.1"),
		filepath.Join(filepath.Dir(cfg.RowsFile), "trademarks.tsv.2"),
		filepath.Join(cfg.DataDir, ".ckpt", "state.json"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s did not arrive: %v", p, err)
		}
	}
	// The legacy paths are gone.
	for _, p := range []string{"results.txt", "done.lst", "trademarks.tsv", "data"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("legacy %s is still there", p)
		}
	}
}

func TestMigrateOutputsKeepsBothWhenTargetExists(t *testing.T) {
	cfg := setupMigration(t, config.DefaultConfig())
	if err := os.MkdirAll(filepath.Dir(cfg.DoneFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.DoneFile, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("done.lst", []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrateOutputs(cfg)

	got, err := os.ReadFile(cfg.DoneFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Errorf("configured done.lst was overwritten: %q", got)
	}
	if _, err := os.Stat("done.lst"); err != nil {
		t.Error("legacy done.lst was removed instead of kept")
	}
}

func TestMigrateOutputsIdentitySkips(t *testing.T) {
	// A config that still points at the root: the migration must not try to
	// move a file onto itself.
	cfg := config.DefaultConfig()
	cfg.DataDir = "data"
	cfg.ResultsFile = "results.txt"
	cfg.RowsFile = "trademarks.tsv"
	cfg.DoneFile = "done.lst"
	cfg.FailedFile = "failed.lst"
	cfg.ShortFile = "short.lst"
	setupMigration(t, cfg)
	if err := os.WriteFile("done.lst", []byte("stay\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	migrateOutputs(cfg)

	got, err := os.ReadFile("done.lst")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "stay\n" {
		t.Errorf("done.lst was disturbed: %q", got)
	}
}
func TestMigrateOutputsNoLegacyIsNoop(t *testing.T) {
	cfg := setupMigration(t, config.DefaultConfig())
	migrateOutputs(cfg)
	// The migration creates nothing on its own: an empty run must not leave
	// a results/ tree behind.
	if _, err := os.Stat("results"); !os.IsNotExist(err) {
		t.Error("migration created results/ on an empty run")
	}
}

func TestIsRowsSidecar(t *testing.T) {
	yes := []string{
		"trademarks.tsv", "trademarks.tsv.1", "trademarks.tsv.42",
		"trademarks.tsv.idx", "trademarks.tsv.idx.tmp",
		"trademarks.tsv.idx.progress-log",
	}
	no := []string{
		"results.txt", "done.lst", "task.txt", "trademarks.tsv.1a",
		"trademarks.tsv.idx.extra", "other.tsv.idx",
	}
	for _, name := range yes {
		if !isRowsSidecar(name) {
			t.Errorf("isRowsSidecar(%q) = false, want true", name)
		}
	}
	for _, name := range no {
		if isRowsSidecar(name) {
			t.Errorf("isRowsSidecar(%q) = true, want false", name)
		}
	}
}
