package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"wipos/internal/config"
)

// migrateOutputs moves legacy root-level output files and directories into
// their configured locations (the results/ tree by default) exactly once.
//
// Earlier builds wrote results.txt, trademarks.tsv (+ .idx sidecars and
// rotated parts), done.lst, failed.lst, short.lst and the data/ directory
// straight into the working directory. Everything now lives under results/,
// and this one-time migration carries the old state over so resume progress
// (done.lst, the row index, checkpoints) survives the change of layout.
//
// Rules per pair (legacy path → configured path):
//   - identical paths (after cleaning): nothing to do;
//   - only legacy exists: rename it into place, creating the target dir;
//   - both exist: keep both — the configured path wins, the legacy file is
//     left untouched and a warning is logged so the operator can merge or
//     delete it by hand;
//   - only the configured path exists: nothing to do.
func migrateOutputs(cfg config.Config) {
	for _, m := range []struct{ legacy, target string }{
		{"results.txt", cfg.ResultsFile},
		{"done.lst", cfg.DoneFile},
		{"failed.lst", cfg.FailedFile},
		{"short.lst", cfg.ShortFile},
	} {
		moveFile(m.legacy, m.target)
	}
	// The rows file travels with its sidecars: the dedupe index, the
	// progress log and the rotated parts all describe the same rows.
	moveRowsWithSidecars(cfg.RowsFile)
	// data/ moves whole, checkpoints inside it included.
	moveDir("data", cfg.DataDir)
}

// moveFile renames a single legacy file into its configured location,
// following the pair rules described on migrateOutputs.
func moveFile(legacy, target string) {
	if samePath(legacy, target) {
		return
	}
	if !fileExists(legacy) {
		return
	}
	if fileExists(target) {
		log.Printf("migration: %s already has a newer copy under %s; leaving old %s in place", target, filepath.Dir(target), legacy)
		return
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		log.Printf("migration: create %s: %v", filepath.Dir(target), err)
		return
	}
	if err := os.Rename(legacy, target); err != nil {
		log.Printf("migration: move %s -> %s: %v", legacy, target, err)
		return
	}
	log.Printf("migration: moved %s -> %s", legacy, target)
}

// moveRowsWithSidecars moves the rows file together with every sidecar that
// belongs to it: the dedupe index (.idx), its temp copy (.idx.tmp), the
// rotation progress log (.idx.progress-log) and the rotated parts (.N).
func moveRowsWithSidecars(rowsPath string) {
	if samePath("trademarks.tsv", rowsPath) {
		return
	}
	dir := filepath.Dir(rowsPath)
	entries, err := os.ReadDir(".")
	if err != nil {
		log.Printf("migration: list .: %v", err)
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !isRowsSidecar(name) {
			continue
		}
		target := filepath.Join(dir, name)
		if fileExists(target) {
			log.Printf("migration: %s already has a newer copy under %s; leaving old %s in place", target, dir, name)
			continue
		}
		// The target directory is created on demand, so a run without
		// legacy rows files does not get an empty results/ tree.
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("migration: create %s: %v", dir, err)
			return
		}
		if err := os.Rename(name, target); err != nil {
			log.Printf("migration: move %s -> %s: %v", name, target, err)
			continue
		}
		log.Printf("migration: moved %s -> %s", name, target)
	}
}

// isRowsSidecar reports whether a root-level file belongs to the legacy
// trademarks.tsv family: the file itself, a rotated part (.N) or one of the
// index sidecars.
func isRowsSidecar(name string) bool {
	if name == "trademarks.tsv" {
		return true
	}
	if rest, ok := strings.CutPrefix(name, "trademarks.tsv."); ok {
		switch {
		case rest == "idx" || rest == "idx.tmp" || rest == "idx.progress-log":
			return true
		case isAllDigits(rest): // rotated part trademarks.tsv.N
			return true
		}
	}
	return false
}

// moveDir renames a whole legacy directory into its configured location.
// Rename is atomic when both are on the same volume, so the data directory —
// checkpoints inside it included — changes place in one step.
func moveDir(legacy, target string) {
	if samePath(legacy, target) {
		return
	}
	if !dirExists(legacy) {
		return
	}
	if dirExists(target) {
		log.Printf("migration: %s already exists; leaving old %s/ in place — merge its raw grids by hand if needed", target, legacy)
		return
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		log.Printf("migration: create %s: %v", filepath.Dir(target), err)
		return
	}
	if err := os.Rename(legacy, target); err != nil {
		log.Printf("migration: move %s -> %s: %v", legacy, target, err)
		return
	}
	log.Printf("migration: moved %s -> %s", legacy, target)
}

// samePath compares two paths after cleaning; it is a cheap textual check —
// sufficient here because both sides come from the same config strings.
func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
