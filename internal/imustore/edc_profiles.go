package imustore

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// UpsertSurface validates and adds or replaces a SurfaceProfile (case-insensitive by Name).
func (s *MachineStore) UpsertSurface(p SurfaceProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("imustore: surface profile name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if p.LearnedAt == "" {
		p.LearnedAt = now
	}
	if idx := slices.IndexFunc(s.data.Surfaces, func(cur SurfaceProfile) bool {
		return strings.EqualFold(cur.Name, p.Name)
	}); idx >= 0 {
		s.data.Surfaces[idx] = p
	} else {
		s.data.Surfaces = append(s.data.Surfaces, p)
	}
	s.data.UpdatedAt = now
	return s.saveLocked()
}

// DeleteSurface removes the named SurfaceProfile (case-insensitive) and saves atomically.
func (s *MachineStore) DeleteSurface(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("imustore: surface profile name is required")
	}
	idx := slices.IndexFunc(s.data.Surfaces, func(cur SurfaceProfile) bool {
		return strings.EqualFold(cur.Name, name)
	})
	if idx < 0 {
		return fmt.Errorf("imustore: surface %q not found", name)
	}
	s.data.Surfaces = slices.Delete(s.data.Surfaces, idx, idx+1)
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

// ClearSurfaces removes all enrolled SurfaceProfiles while preserving other store data.
func (s *MachineStore) ClearSurfaces() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Surfaces = nil
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

// Surfaces returns a defensive copy of all enrolled surface tap fingerprints.
func (s *MachineStore) Surfaces() []SurfaceProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.data.Surfaces)
}

// UpsertGesture validates and adds or replaces a CustomGesture (case-insensitive by Name).
func (s *MachineStore) UpsertGesture(g CustomGesture) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return errors.New("imustore: custom gesture name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if g.LearnedAt == "" {
		g.LearnedAt = now
	}
	if idx := slices.IndexFunc(s.data.Gestures, func(cur CustomGesture) bool {
		return strings.EqualFold(cur.Name, g.Name)
	}); idx >= 0 {
		s.data.Gestures[idx] = g
	} else {
		s.data.Gestures = append(s.data.Gestures, g)
	}
	s.data.UpdatedAt = now
	return s.saveLocked()
}

// DeleteGesture removes the named CustomGesture (case-insensitive) and saves atomically.
func (s *MachineStore) DeleteGesture(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("imustore: custom gesture name is required")
	}
	idx := slices.IndexFunc(s.data.Gestures, func(cur CustomGesture) bool {
		return strings.EqualFold(cur.Name, name)
	})
	if idx < 0 {
		return fmt.Errorf("imustore: gesture %q not found", name)
	}
	s.data.Gestures = slices.Delete(s.data.Gestures, idx, idx+1)
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

// ClearGestures removes all enrolled CustomGestures while preserving other store data.
func (s *MachineStore) ClearGestures() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Gestures = nil
	s.data.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveLocked()
}

// Gestures returns a defensive copy of all enrolled custom air-writing gestures.
func (s *MachineStore) Gestures() []CustomGesture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.data.Gestures)
}
