package terminalapp

import (
	"fmt"
	"sync"
)

type SessionFactory func() (Chatter, error)

type sessionInfo struct {
	ID           uint64
	Name         string
	MessageCount int
	Active       bool
}

type storedSession struct {
	id      uint64
	name    string
	chatter Chatter
}

type sessionStore struct {
	mu         sync.RWMutex
	newSession SessionFactory
	sessions   []storedSession
	activeID   uint64
	nextID     uint64
}

func newSessionStore(factory SessionFactory) (*sessionStore, error) {
	if factory == nil {
		return nil, fmt.Errorf("create session store: session factory is required")
	}

	store := &sessionStore{newSession: factory}
	if _, err := store.Create(); err != nil {
		return nil, fmt.Errorf("create initial chat session: %w", err)
	}
	return store, nil
}

func (s *sessionStore) Active() (sessionInfo, Chatter) {
	s.mu.RLock()
	session := s.activeLocked()
	s.mu.RUnlock()

	return describeSession(session, true), session.chatter
}

func (s *sessionStore) List() []sessionInfo {
	sessions, activeID := s.snapshot()
	result := make([]sessionInfo, 0, len(sessions))
	for _, session := range sessions {
		result = append(
			result,
			describeSessionWithHistory(session, session.id == activeID),
		)
	}
	return result
}

func (s *sessionStore) Metadata() []sessionInfo {
	sessions, activeID := s.snapshot()
	result := make([]sessionInfo, 0, len(sessions))
	for _, session := range sessions {
		result = append(result, describeSession(session, session.id == activeID))
	}
	return result
}

func (s *sessionStore) snapshot() ([]storedSession, uint64) {
	s.mu.RLock()
	sessions := append([]storedSession(nil), s.sessions...)
	activeID := s.activeID
	s.mu.RUnlock()
	return sessions, activeID
}

func (s *sessionStore) Create() (sessionInfo, error) {
	chatter, err := s.newSession()
	if err != nil {
		return sessionInfo{}, err
	}
	if chatter == nil {
		return sessionInfo{}, fmt.Errorf("session factory returned a nil chatter")
	}

	s.mu.Lock()
	s.nextID++
	session := storedSession{
		id:      s.nextID,
		name:    fmt.Sprintf("Chat %d", s.nextID),
		chatter: chatter,
	}
	s.sessions = append(s.sessions, session)
	s.activeID = session.id
	s.mu.Unlock()
	return sessionInfo{ID: session.id, Name: session.name, Active: true}, nil
}

func (s *sessionStore) Switch(id uint64) (sessionInfo, error) {
	s.mu.Lock()
	for _, session := range s.sessions {
		if session.id == id {
			s.activeID = id
			s.mu.Unlock()
			return describeSession(session, true), nil
		}
	}
	s.mu.Unlock()
	return sessionInfo{}, fmt.Errorf("chat session %d not found", id)
}

func (s *sessionStore) Remove(id uint64) (removed sessionInfo, active sessionInfo, err error) {
	s.mu.Lock()
	if len(s.sessions) == 1 {
		s.mu.Unlock()
		return sessionInfo{}, sessionInfo{}, fmt.Errorf("cannot remove the only chat session")
	}

	index := -1
	var removedSession storedSession
	for i, session := range s.sessions {
		if session.id == id {
			index = i
			removedSession = session
			break
		}
	}
	if index < 0 {
		s.mu.Unlock()
		return sessionInfo{}, sessionInfo{}, fmt.Errorf("chat session %d not found", id)
	}

	removedWasActive := s.activeID == id
	s.sessions = append(s.sessions[:index], s.sessions[index+1:]...)
	if removedWasActive {
		if index >= len(s.sessions) {
			index = len(s.sessions) - 1
		}
		s.activeID = s.sessions[index].id
	}

	current := s.activeLocked()
	s.mu.Unlock()
	return describeSession(removedSession, removedWasActive),
		describeSession(current, true),
		nil
}

func (s *sessionStore) activeLocked() storedSession {
	for _, session := range s.sessions {
		if session.id == s.activeID {
			return session
		}
	}
	return storedSession{}
}

func describeSession(session storedSession, active bool) sessionInfo {
	return sessionInfo{
		ID:     session.id,
		Name:   session.name,
		Active: active,
	}
}

func describeSessionWithHistory(session storedSession, active bool) sessionInfo {
	info := describeSession(session, active)
	if history, ok := session.chatter.(HistoryProvider); ok {
		info.MessageCount = len(history.History())
	}
	return info
}
