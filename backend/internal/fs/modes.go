package fs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const modeMetaFile = ".modes.json"

type modeStore struct {
	mu    sync.Mutex
	path  string
	modes map[string]string
}

func newModeStore(root string) *modeStore {
	m := &modeStore{
		path:  filepath.Join(root, modeMetaFile),
		modes: map[string]string{},
	}
	if data, err := os.ReadFile(m.path); err == nil {
		_ = json.Unmarshal(data, &m.modes)
	}
	return m
}

func (m *modeStore) get(vp string) (string, bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	mode, ok := m.modes[vp]
	return mode, ok
}

func (m *modeStore) set(vp, mode string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.modes[vp] = mode
	m.saveLocked()
}

func (m *modeStore) move(src, dst string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if mode, ok := m.modes[src]; ok {
		m.modes[dst] = mode
		delete(m.modes, src)
		m.saveLocked()
	}
}

func (m *modeStore) copyDir(src, dst string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := strings.TrimSuffix(src, "/") + "/"
	for key, mode := range m.modes {
		if key == src || strings.HasPrefix(key, prefix) {
			m.modes[dst+strings.TrimPrefix(key, strings.TrimSuffix(src, "/"))] = mode
		}
	}
	m.saveLocked()
}

func (m *modeStore) remove(vp string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := strings.TrimSuffix(vp, "/") + "/"
	changed := false
	for key := range m.modes {
		if key == vp || strings.HasPrefix(key, prefix) {
			delete(m.modes, key)
			changed = true
		}
	}
	if changed {
		m.saveLocked()
	}
}

func (m *modeStore) saveLocked() {
	data, err := json.Marshal(m.modes)
	if err != nil {
		return
	}
	_ = os.WriteFile(m.path, data, 0o644)
}
