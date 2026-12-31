package secret

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Settings are the user's choices.
type Settings struct {
	RestartOnCrash bool   `json:"restart_on_crash"`
	Server         string `json:"server"`
	Lang           string `json:"lang,omitempty"` // of the interface
}

type fileData struct {
	Key       []byte            `json:"key"` // protected
	ID        string            `json:"id"`
	Password  []byte            `json:"password"` // protected
	IsDefault bool              `json:"is_default"`
	CleanExit bool              `json:"clean_exit"`
	Settings  Settings          `json:"settings"`
	Peers     map[string][]byte `json:"peers,omitempty"`  // protected
	Recent    []string          `json:"recent,omitempty"` // keys of Peers, last used first
	Wake      []byte            `json:"wake,omitempty"`   // protected; wakes this machine
	Wakes     map[string][]byte `json:"wakes,omitempty"`  // protected; wake others, by ID
	Extra     []byte            `json:"extra,omitempty"`  // protected; the service's
}

// Store holds the identity, the one active password and settings. Every
// change is on disk before the call returns.
type Store struct {
	mu   sync.Mutex
	path string
	d    fileData
	key  ed25519.PrivateKey
	pw   string
}

// Open loads the store in dir, creating it on first use.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "config.json")}
	var firstErr error
	for _, p := range []string{s.path, s.path + ".bak"} {
		err := s.load(p)
		if err == nil {
			if p != s.path {
				os.Rename(s.path, s.path+".bad")
				return s, s.saveLocked()
			}
			return s, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if !errors.Is(firstErr, fs.ErrNotExist) {
		// Neither copy is readable. Keep the damaged file for inspection.
		if err := os.Rename(s.path, s.path+".bad"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	s.key, s.pw = key, RandomPassword()
	s.d = fileData{Settings: Settings{RestartOnCrash: true}, Peers: map[string][]byte{}}
	return s, s.saveLocked()
}

func (s *Store) load(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var d fileData
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	key, err := unprotect(d.Key)
	if err != nil {
		return err
	}
	pw, err := unprotect(d.Password)
	if err != nil {
		return err
	}
	if len(key) != ed25519.PrivateKeySize || len(pw) == 0 {
		return errors.New("incomplete config")
	}
	if d.Peers == nil {
		d.Peers = map[string][]byte{}
	}
	s.d, s.key, s.pw = d, key, string(pw)
	return nil
}

// saveLocked writes a temp file, flushes it, keeps the previous version as
// .bak and swaps, so a power cut leaves at least one readable copy.
func (s *Store) saveLocked() error {
	var err error
	if s.d.Key, err = protect(s.key); err != nil {
		return err
	}
	if s.d.Password, err = protect([]byte(s.pw)); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.d, "", " ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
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
	if err := os.Rename(s.path, s.path+".bak"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) update(f func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
	return s.saveLocked()
}

// Key is the device key that owns the ID.
func (s *Store) Key() ed25519.PrivateKey { return s.key }

// ID is the last ID the server gave us, or "".
func (s *Store) ID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.ID
}

// SetID remembers the ID.
func (s *Store) SetID(id string) error {
	if s.ID() == id {
		return nil
	}
	return s.update(func() { s.d.ID = id })
}

// Password returns the one password that currently works.
func (s *Store) Password() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pw, s.d.IsDefault
}

// SetDefault replaces the password with a permanent one.
func (s *Store) SetDefault(pw string) error {
	pw = Normalize(pw)
	if !validDefault(pw) {
		return ErrTooShort
	}
	if easy(pw) {
		return ErrEasy
	}
	return s.update(func() { s.pw, s.d.IsDefault = pw, true })
}

// ClearDefault goes back to a random password.
func (s *Store) ClearDefault() error {
	return s.update(func() { s.pw, s.d.IsDefault = RandomPassword(), false })
}

// Regenerate makes a new random password. It does nothing to a default one.
func (s *Store) Regenerate() error {
	return s.update(func() {
		if !s.d.IsDefault {
			s.pw = RandomPassword()
		}
	})
}

// MarkCleanExit records that the user chose to quit.
func (s *Store) MarkCleanExit() error { return s.update(func() { s.d.CleanExit = true }) }

// OnStart applies the password rule: a random password survives crashes and
// reboots, but is replaced once the user has quit on purpose.
func (s *Store) OnStart() error {
	s.mu.Lock()
	clean := s.d.CleanExit
	s.mu.Unlock()
	if !clean {
		return nil
	}
	return s.update(func() {
		s.d.CleanExit = false
		if !s.d.IsDefault {
			s.pw = RandomPassword()
		}
	})
}

// Settings returns the current settings.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Settings
}

// SetSettings saves settings.
func (s *Store) SetSettings(v Settings) error { return s.update(func() { s.d.Settings = v }) }

// Extra is what SetExtra saved, or nil.
func (s *Store) Extra() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := unprotect(s.d.Extra)
	return b
}

// SetExtra keeps b, protected like a password.
func (s *Store) SetExtra(b []byte) error {
	p, err := protect(b)
	if err != nil {
		return err
	}
	return s.update(func() { s.d.Extra = p })
}

// Peer returns a remembered password for another machine.
func (s *Store) Peer(id string) (string, bool) {
	s.mu.Lock()
	b, ok := s.d.Peers[id]
	s.mu.Unlock()
	if !ok {
		return "", false
	}
	pw, err := unprotect(b)
	return string(pw), err == nil
}

// Peers lists the IDs with a remembered password, last used first.
func (s *Store) Peers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.d.Peers))
	for _, id := range s.d.Recent {
		if s.d.Peers[id] != nil && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.d.Peers)) { // saved by an older version
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *Store) forgetLocked(id string) {
	delete(s.d.Peers, id)
	s.d.Recent = slices.DeleteFunc(s.d.Recent, func(x string) bool { return x == id })
}

// RememberPeer saves another machine's password and puts it first in Peers.
func (s *Store) RememberPeer(id, pw string) error {
	b, err := protect([]byte(pw))
	if err != nil {
		return err
	}
	return s.update(func() {
		s.forgetLocked(id)
		s.d.Peers[id] = b
		s.d.Recent = slices.Insert(s.d.Recent, 0, id)
	})
}

// ForgetPeer removes a remembered password.
func (s *Store) ForgetPeer(id string) error {
	return s.update(func() { s.forgetLocked(id); delete(s.d.Wakes, id) })
}

// Wake is the key for waking this machine, or "" if that is off.
func (s *Store) Wake() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return unseal(s.d.Wake)
}

// SetWake saves the key for waking this machine.
func (s *Store) SetWake(key string) error {
	b, err := seal(key)
	if err != nil {
		return err
	}
	return s.update(func() { s.d.Wake = b })
}

// PeerWake is the key for waking another machine, or "".
func (s *Store) PeerWake(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return unseal(s.d.Wakes[id])
}

// SetPeerWake saves the key for waking another machine, or forgets it.
func (s *Store) SetPeerWake(id, key string) error {
	if s.PeerWake(id) == key {
		return nil
	}
	b, err := seal(key)
	if err != nil {
		return err
	}
	return s.update(func() {
		if s.d.Wakes == nil {
			s.d.Wakes = map[string][]byte{}
		}
		if s.d.Wakes[id] = b; b == nil {
			delete(s.d.Wakes, id)
		}
	})
}

// seal and unseal leave nothing as nothing.
func seal(v string) ([]byte, error) {
	if v == "" {
		return nil, nil
	}
	return protect([]byte(v))
}

func unseal(b []byte) string {
	if b == nil {
		return ""
	}
	v, _ := unprotect(b)
	return string(v)
}
