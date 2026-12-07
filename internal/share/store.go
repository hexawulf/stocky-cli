package share

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

var (
	// ErrInvalidID is returned when an ID fails ValidID before any path access.
	ErrInvalidID = errors.New("invalid card id")
	// ErrIDExists is returned when O_EXCL detects a colliding ID on create.
	ErrIDExists = errors.New("card id already exists")
	// ErrStorageFull is returned when disk free space or store cap blocks writes.
	ErrStorageFull = errors.New("storage limit reached")
)

// StoreStats reports current on-disk card count and total byte usage.
type StoreStats struct {
	Cards      int    `json:"cards"`
	TotalBytes int64  `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"`
	MinFree    uint64 `json:"minFree"`
	MaxStore   uint64 `json:"maxStore"`
}

// Store persists rendered cards (c/<id>.png, c/<id>.html) and metadata (meta/<id>.json).
type Store struct {
	root        string
	cDir        string
	metaDir     string
	minFree     uint64
	maxStore    uint64
	freeBytesFn func(string) (uint64, error)

	mu         sync.Mutex
	totalBytes int64
	cardCount  int
}

// StoreConfig configures a Store.
type StoreConfig struct {
	DataDir     string
	MinFree     uint64
	MaxStore    uint64
	FreeBytesFn func(string) (uint64, error)
}

// OpenStore initializes the store directory layout (0750) and measures current usage.
func OpenStore(cfg StoreConfig) (*Store, error) {
	if cfg.DataDir == "" {
		return nil, errors.New("data-dir is required")
	}
	abs, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data-dir: %w", err)
	}
	cDir := filepath.Join(abs, "c")
	metaDir := filepath.Join(abs, "meta")
	for _, d := range []string{abs, cDir, metaDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("create store dir %s: %w", d, err)
		}
	}
	fn := cfg.FreeBytesFn
	if fn == nil {
		fn = defaultFreeBytes
	}
	s := &Store{
		root:        abs,
		cDir:        cDir,
		metaDir:     metaDir,
		minFree:     cfg.MinFree,
		maxStore:    cfg.MaxStore,
		freeBytesFn: fn,
	}
	if err := s.measure(); err != nil {
		return nil, err
	}
	return s, nil
}

// CDir returns the directory holding public card HTML and PNG files.
func (s *Store) CDir() string { return s.cDir }

func (s *Store) measure() error {
	var total int64
	for _, dir := range []string{s.cDir, s.metaDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("read store dir: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			total += info.Size()
		}
	}
	metaEntries, err := os.ReadDir(s.metaDir)
	if err != nil {
		return fmt.Errorf("read meta dir: %w", err)
	}
	cards := 0
	for _, e := range metaEntries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			cards++
		}
	}
	s.mu.Lock()
	s.totalBytes = total
	s.cardCount = cards
	s.mu.Unlock()
	return nil
}

// CheckStorage verifies that free disk space >= minFree and store usage + incoming <= maxStore.
func (s *Store) CheckStorage(incoming int64) error {
	free, err := s.freeBytesFn(s.root)
	if err != nil {
		return fmt.Errorf("check free disk space: %w", err)
	}
	if s.minFree > 0 && free < s.minFree {
		return ErrStorageFull
	}
	s.mu.Lock()
	cur := s.totalBytes
	s.mu.Unlock()
	if s.maxStore > 0 && uint64(cur+incoming) > s.maxStore {
		return ErrStorageFull
	}
	return nil
}

// Save writes c/<id>.png (0644), c/<id>.html (0644), and meta/<id>.json (0600)
// atomically, using O_EXCL on meta/<id>.json to guarantee no ID overwrite.
func (s *Store) Save(meta CardMeta, pngBytes, htmlBytes []byte) error {
	if !ValidID(meta.ID) {
		return ErrInvalidID
	}

	// Compute total bytes accurately including serialized metadata.
	meta.Bytes = int64(len(pngBytes) + len(htmlBytes))
	metaRaw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	meta.Bytes = int64(len(pngBytes) + len(htmlBytes) + len(metaRaw) + 1)
	metaRaw, err = json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	metaRaw = append(metaRaw, '\n')

	if err := s.CheckStorage(int64(len(pngBytes) + len(htmlBytes) + len(metaRaw))); err != nil {
		return err
	}

	pngPath := filepath.Join(s.cDir, meta.ID+".png")
	htmlPath := filepath.Join(s.cDir, meta.ID+".html")
	metaPath := filepath.Join(s.metaDir, meta.ID+".json")

	// Claim ID atomically via O_EXCL so two concurrent creates can never collide.
	claim, err := os.OpenFile(metaPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrIDExists
		}
		return fmt.Errorf("claim card id: %w", err)
	}
	_ = claim.Close()

	rollback := func() {
		_ = os.Remove(pngPath)
		_ = os.Remove(htmlPath)
		_ = os.Remove(metaPath)
	}

	if err := writeAtomicSync(s.cDir, pngPath, pngBytes, 0o644); err != nil {
		rollback()
		return fmt.Errorf("write card png: %w", err)
	}
	if err := writeAtomicSync(s.cDir, htmlPath, htmlBytes, 0o644); err != nil {
		rollback()
		return fmt.Errorf("write card html: %w", err)
	}
	if err := writeAtomicSync(s.metaDir, metaPath, metaRaw, 0o600); err != nil {
		rollback()
		return fmt.Errorf("write card meta: %w", err)
	}

	s.mu.Lock()
	s.totalBytes += int64(len(pngBytes) + len(htmlBytes) + len(metaRaw))
	s.cardCount++
	s.mu.Unlock()
	return nil
}

// Delete removes a card if id is valid, exists, and token matches meta.TokenSHA256.
// Returns (false, nil) for both unknown IDs and wrong tokens.
func (s *Store) Delete(id, token string) (bool, error) {
	if !ValidID(id) {
		return false, nil
	}
	meta, err := s.readMeta(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !VerifyToken(token, meta.TokenSHA256) {
		return false, nil
	}
	return s.removeFiles(id)
}

// AdminRemove deletes a card by ID without checking a delete token.
func (s *Store) AdminRemove(id string) (bool, error) {
	if !ValidID(id) {
		return false, ErrInvalidID
	}
	if _, err := s.readMeta(id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return s.removeFiles(id)
}

func (s *Store) removeFiles(id string) (bool, error) {
	paths := []string{
		filepath.Join(s.cDir, id+".png"),
		filepath.Join(s.cDir, id+".html"),
		filepath.Join(s.metaDir, id+".json"),
	}
	var freed int64
	removedAny := false
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			freed += fi.Size()
		}
		if err := os.Remove(p); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return false, fmt.Errorf("remove %s: %w", filepath.Base(p), err)
			}
		} else {
			removedAny = true
		}
	}
	if removedAny {
		s.mu.Lock()
		s.totalBytes -= freed
		if s.totalBytes < 0 {
			s.totalBytes = 0
		}
		if s.cardCount > 0 {
			s.cardCount--
		}
		s.mu.Unlock()
	}
	return removedAny, nil
}

func (s *Store) readMeta(id string) (CardMeta, error) {
	raw, err := os.ReadFile(filepath.Join(s.metaDir, id+".json"))
	if err != nil {
		return CardMeta{}, err
	}
	var m CardMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return CardMeta{}, fmt.Errorf("parse card meta: %w", err)
	}
	return m, nil
}

// List returns metadata for all stored cards sorted by createdAt descending.
func (s *Store) List() ([]CardMeta, error) {
	entries, err := os.ReadDir(s.metaDir)
	if err != nil {
		return nil, fmt.Errorf("list meta dir: %w", err)
	}
	out := make([]CardMeta, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		id := e.Name()[:len(e.Name())-len(".json")]
		if !ValidID(id) {
			continue
		}
		m, err := s.readMeta(id)
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Stats returns current card count, byte total, and free disk space.
func (s *Store) Stats() (StoreStats, error) {
	free, err := s.freeBytesFn(s.root)
	if err != nil {
		return StoreStats{}, err
	}
	s.mu.Lock()
	cards := s.cardCount
	total := s.totalBytes
	s.mu.Unlock()
	return StoreStats{
		Cards:      cards,
		TotalBytes: total,
		FreeBytes:  free,
		MinFree:    s.minFree,
		MaxStore:   s.maxStore,
	}, nil
}

func writeAtomicSync(dir, dst string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		cleanup()
		return err
	}
	return nil
}
