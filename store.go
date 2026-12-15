package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/deposit-protected-commission-manager/internal/commission"
)

// Store keeps the commission book in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever the maker points
// -data at, so it can live in a folder that is already being backed up or on a
// pen drive that goes home at night. Writes go to a temporary file in the same
// directory and are then renamed over the old one, so a crash, a full disk or
// a closed laptop leaves the previous good file intact rather than half of a
// new one.
//
// That matters more here than in most tools. The file holds the only record of
// whose money the maker is holding, and a half-written one would be a ledger
// that no longer reconciles.
type Store struct {
	mu       sync.RWMutex
	path     string
	register *commission.Register
	// problems is whatever Validate found in the file as it was loaded. It is
	// reported, never repaired: rewriting somebody's ledger to make it add up
	// is exactly what an append-only record exists to prevent.
	problems map[string][]string
}

// OpenStore loads the data file, or starts an empty book if there is not one
// yet. It does not create the file until something is saved, so running the
// tool to look at it leaves nothing behind.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, register: commission.New(), problems: map[string][]string{}}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return s, nil
	}
	loaded := commission.New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	loaded.Normalise()
	s.register = loaded
	s.problems = loaded.Validate()
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface so the maker always knows which file they are editing.
func (s *Store) Path() string { return s.path }

// Problems is what was wrong with the file when it was loaded.
func (s *Store) Problems() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string][]string, len(s.problems))
	for ref, list := range s.problems {
		out[ref] = append([]string(nil), list...)
	}
	return out
}

// Read runs fn against the book under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *commission.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against the book under a write lock and saves the file if fn
// succeeds. Nothing is saved if fn fails.
//
// This is where the one dangerous case is handled: a change that is accepted
// by the domain but cannot be written to disk. The in-memory book would then be
// ahead of the file, and the next restart would quietly lose a deposit. So a
// failed save reverts memory to the copy taken before fn ran, and the error
// goes back to the caller. The maker sees a refusal and a book that still
// matches the file, which is the only honest outcome.
func (s *Store) Write(fn func(r *commission.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not take a safety copy before the change: %w", err)
	}
	if err := fn(s.register); err != nil {
		// The domain refuses an edit before it touches anything, so memory is
		// still sound here; the snapshot is for the save, not for this.
		return err
	}
	if err := s.save(); err != nil {
		restored := commission.New()
		if unmarshalErr := json.Unmarshal(snapshot, restored); unmarshalErr == nil {
			restored.Normalise()
			s.register = restored
		}
		return err
	}
	s.problems = s.register.Validate()
	return nil
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the commission book: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// The book holds somebody's customers, their contact details and the
	// payment references on their deposits. It is readable by its owner and
	// nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
