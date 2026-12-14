package deploy

import (
	"context"
	"fmt"
	"time"
)

type observedKey struct {
	projectID   int64
	environment string
	version     string
}

func (s *Store) RecordObserved(ctx context.Context, projectID int64, environment, version string) error {
	key := observedKey{
		projectID:   projectID,
		environment: capStr(environment, maxEnvironment),
		version:     capStr(version, maxVersion),
	}

	s.observedMu.Lock()
	if elem, ok := s.observed[key]; ok {
		s.observedOrder.MoveToBack(elem)
		s.observedMu.Unlock()
		return nil
	}
	s.observedMu.Unlock()

	// ON CONFLICT DO NOTHING без RETURNING: RowsAffected 0 (конфликт) — тоже успех.
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO deployments (project_id, version, environment, deployed_at)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (project_id, environment, version) DO NOTHING`,
		key.projectID, key.version, key.environment, time.Now().UTC()); err != nil {
		s.forgetObserved(key)
		return fmt.Errorf("deploy: observed: %w", err)
	}

	// Ключ кэшируется только после успешного statement: провалившийся вызов
	// не кэшируется, и следующая попытка гарантированно доходит до БД.
	s.observedMu.Lock()
	if elem, ok := s.observed[key]; ok {
		s.observedOrder.MoveToBack(elem)
	} else {
		if len(s.observed) >= s.observedMax {
			s.evictOldestObservedLocked()
		}
		s.observed[key] = s.observedOrder.PushBack(key)
	}
	s.observedMu.Unlock()
	return nil
}

// Вызывающий обязан держать observedMu. Front — самый давно не трогавшийся ключ.
func (s *Store) evictOldestObservedLocked() {
	front := s.observedOrder.Front()
	if front == nil {
		return
	}
	s.observedOrder.Remove(front)
	delete(s.observed, front.Value.(observedKey))
}

func (s *Store) forgetObserved(key observedKey) {
	s.observedMu.Lock()
	if elem, ok := s.observed[key]; ok {
		s.observedOrder.Remove(elem)
		delete(s.observed, key)
	}
	s.observedMu.Unlock()
}
