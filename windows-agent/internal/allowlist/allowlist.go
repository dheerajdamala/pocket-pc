package allowlist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Device struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	PublicKey  string    `json:"public_key"`
	PairedAt   time.Time `json:"paired_at"`
	LastSeen   time.Time `json:"last_seen,omitempty"`
	Revoked    bool      `json:"revoked"`
}

type Store struct {
	mu      sync.RWMutex
	path    string
	devices map[string]*Device
}

func Open(path string) (*Store, error) {
	s := &Store{
		path:    path,
		devices: make(map[string]*Device),
	}
	if data, err := os.ReadFile(path); err == nil {
		var list []*Device
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, err
		}
		for _, d := range list {
			s.devices[d.DeviceID] = d
		}
	}
	return s, nil
}

func (s *Store) AddOrUpdate(d Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := d
	s.devices[d.DeviceID] = &cp
	return s.saveLocked()
}

func (s *Store) IsAuthorized(deviceID string) (*Device, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.devices[deviceID]
	if !ok || d.Revoked {
		return nil, false
	}
	cp := *d
	return &cp, true
}

func (s *Store) Revoke(deviceID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[deviceID]
	if !ok {
		return false, nil
	}
	d.Revoked = true
	return true, s.saveLocked()
}

func (s *Store) List() []Device {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Device, 0, len(s.devices))
	for _, d := range s.devices {
		out = append(out, *d)
	}
	return out
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	list := make([]*Device, 0, len(s.devices))
	for _, d := range s.devices {
		list = append(list, d)
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, raw, 0o600)
}
