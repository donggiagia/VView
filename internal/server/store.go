package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"sync"
)

// store maps device public keys to their permanent IDs.
type store struct {
	mu   sync.Mutex
	path string
	ids  map[string]string
	used map[string]bool
}

func openStore(path string) (*store, error) {
	s := &store{path: path, ids: map[string]string{}, used: map[string]bool{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	// A damaged file must not be silently replaced: that would hand out new
	// IDs to every machine.
	if err := json.Unmarshal(b, &s.ids); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", path, err)
	}
	for _, id := range s.ids {
		s.used[id] = true
	}
	return s, nil
}

func (s *store) lookup(pub []byte) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.ids[base64.StdEncoding.EncodeToString(pub)]
	return id, ok
}

func (s *store) assign(pub []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := base64.StdEncoding.EncodeToString(pub)
	if id, ok := s.ids[k]; ok {
		return id, nil
	}
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(900_000_000))
		if err != nil {
			return "", err
		}
		id := fmt.Sprint(n.Int64() + 100_000_000)
		if s.used[id] {
			continue
		}
		s.ids[k], s.used[id] = id, true
		if err := s.save(); err != nil {
			delete(s.ids, k)
			delete(s.used, id)
			return "", err
		}
		return id, nil
	}
}

func (s *store) save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.Marshal(s.ids)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), "ids-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
