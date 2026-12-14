package deploy

import (
	"context"
	"strings"
	"testing"

	"gitflic.ru/otezvikentiy/gotcha/internal/testenv"
)

func setupObservedStore(t *testing.T, maxEntries int) (*Store, int64) {
	t.Helper()
	pool := testenv.MigratedPG(t)
	ctx := context.Background()

	var orgID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO organizations (slug, name, event_quota) VALUES ('c5-obs', 'C5 Obs', 0) RETURNING id").
		Scan(&orgID); err != nil {
		t.Fatalf("insert org: %v", err)
	}
	var projectID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO projects (org_id, slug, name) VALUES ($1, 'c5-obs', 'C5 Obs') RETURNING id", orgID).
		Scan(&projectID); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	return newStoreWithLimit(pool, maxEntries), projectID
}

func hasObserved(s *Store, projectID int64, environment, version string) bool {
	s.observedMu.Lock()
	defer s.observedMu.Unlock()
	_, ok := s.observed[observedKey{projectID: projectID, environment: environment, version: version}]
	return ok
}

func countDeployments(t *testing.T, s *Store, projectID int64, version string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(),
		"SELECT count(*) FROM deployments WHERE project_id = $1 AND version = $2", projectID, version).
		Scan(&n); err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	return n
}

func TestObservedLRUEvictsOldest(t *testing.T) {
	t.Run("вытеснение самого старого ключа", func(t *testing.T) {
		st, pid := setupObservedStore(t, 2)
		ctx := context.Background()

		for _, v := range []string{"v1", "v2", "v3"} {
			if err := st.RecordObserved(ctx, pid, "prod", v); err != nil {
				t.Fatalf("RecordObserved(%s): %v", v, err)
			}
		}

		if hasObserved(st, pid, "prod", "v1") {
			t.Error("v1 обязан быть вытеснен как самый старый")
		}
		if !hasObserved(st, pid, "prod", "v2") || !hasObserved(st, pid, "prod", "v3") {
			t.Error("v2 и v3 должны остаться в кэше")
		}

		if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
			t.Fatalf("повтор v1 после вытеснения: %v", err)
		}
		if !hasObserved(st, pid, "prod", "v1") {
			t.Error("после повтора v1 снова должен быть в кэше")
		}
		if n := countDeployments(t, st, pid, "v1"); n != 1 {
			t.Errorf("строк v1 в БД = %d, want 1 (повтор после вытеснения — conflict-успех без дубля)", n)
		}
	})

	t.Run("доступ обновляет LRU-порядок", func(t *testing.T) {
		st, pid := setupObservedStore(t, 2)
		ctx := context.Background()

		for _, v := range []string{"v1", "v2"} {
			if err := st.RecordObserved(ctx, pid, "prod", v); err != nil {
				t.Fatalf("RecordObserved(%s): %v", v, err)
			}
		}
		if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
			t.Fatalf("повтор v1: %v", err)
		}
		if err := st.RecordObserved(ctx, pid, "prod", "v3"); err != nil {
			t.Fatalf("RecordObserved(v3): %v", err)
		}

		if hasObserved(st, pid, "prod", "v2") {
			t.Error("v2 обязана быть вытеснена: после доступа v1 она самая давно не трогавшаяся")
		}
		if !hasObserved(st, pid, "prod", "v1") {
			t.Error("v1 не должна быть вытеснена: её тронули позже v2")
		}
		if !hasObserved(st, pid, "prod", "v3") {
			t.Error("v3 — новый ключ, обязан попасть в кэш")
		}
	})
}

func TestObservedErrorDoesNotCacheKey(t *testing.T) {
	st, pid := setupObservedStore(t, 2)
	ctx := context.Background()

	const ghost = int64(424242)
	err := st.RecordObserved(ctx, ghost, "prod", "v1")
	if err == nil {
		t.Fatal("RecordObserved с несуществующим projectID должен вернуть ошибку (FK-violation)")
	}
	if !strings.HasPrefix(err.Error(), "deploy: observed: ") {
		t.Fatalf("ошибка = %q, want обёрнутую с префиксом deploy: observed:", err)
	}
	if hasObserved(st, ghost, "prod", "v1") {
		t.Fatal("после ошибки ключ обязан отсутствовать в кэше")
	}

	// Кэшированный ключ вернул бы nil без БД-запроса — повтор обязан снова дойти до БД.
	if err := st.RecordObserved(ctx, ghost, "prod", "v1"); err == nil {
		t.Fatal("повтор провалившегося ключа = nil, want снова ошибку (следующая попытка доходит до БД)")
	}

	if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
		t.Fatalf("RecordObserved с валидным pid после ошибки: %v", err)
	}
	if n := countDeployments(t, st, pid, "v1"); n != 1 {
		t.Fatalf("строк v1 в БД = %d, want 1", n)
	}
}

func TestObservedRepeatKeySkipsDB(t *testing.T) {
	st, pid := setupObservedStore(t, 2)

	if err := st.RecordObserved(context.Background(), pid, "prod", "v1"); err != nil {
		t.Fatalf("RecordObserved: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	// Любой БД-запрос на отменённом контексте вернул бы ошибку — только кэш даёт nil.
	if err := st.RecordObserved(cancelled, pid, "prod", "v1"); err != nil {
		t.Fatalf("повтор прогретого ключа = %v, want nil без БД-запроса", err)
	}
}
