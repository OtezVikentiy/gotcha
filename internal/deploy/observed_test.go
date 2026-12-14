package deploy_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"gitflic.ru/otezvikentiy/gotcha/internal/deploy"
)

func TestRecordObservedCreatesOneDeployment(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	before := time.Now().UTC()
	if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
		t.Fatalf("RecordObserved: %v", err)
	}

	rows, err := st.Recent(ctx, pid, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("Recent = %d строк, want 1", len(rows))
	}
	d := rows[0]
	if d.Version != "v1" || d.Environment != "prod" {
		t.Fatalf("строка = version %q environment %q, want v1/prod", d.Version, d.Environment)
	}
	if d.URL != "" || d.Changelog != "" {
		t.Fatalf("url/changelog = %q/%q, want пусто", d.URL, d.Changelog)
	}
	if d.DeployedAt.Before(before.Add(-5*time.Second)) || d.DeployedAt.After(time.Now().UTC().Add(5*time.Second)) {
		t.Fatalf("deployed_at = %v, want в пределах ±5s от %v", d.DeployedAt, before)
	}

	if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
		t.Fatalf("повторный RecordObserved: %v", err)
	}
	rows, err = st.Recent(ctx, pid, 10)
	if err != nil {
		t.Fatalf("Recent после повтора: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("после повтора %d строк, want 1 (ключ дедуплируется)", len(rows))
	}
}

func TestRecordObservedConflictAfterRecordIsSuccess(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v1", Environment: "prod", URL: "u-post"}); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
		t.Fatalf("RecordObserved поверх явного POST: %v, want nil (конфликт — успех)", err)
	}

	rows, err := st.Recent(ctx, pid, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("Recent = %d строк, want 1", len(rows))
	}
	if rows[0].URL != "u-post" {
		t.Fatalf("url = %q, want u-post (авто-запись не затирает явную)", rows[0].URL)
	}
}

func TestRecordObservedConcurrentSameKey(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	const n = 8
	start := make(chan struct{})
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- st.RecordObserved(ctx, pid, "prod", "v1")
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("параллельный RecordObserved: %v", err)
		}
	}

	rows, err := st.Recent(ctx, pid, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("Recent = %d строк, want 1", len(rows))
	}
}

func TestRecordObservedCapsMatchStoredValues(t *testing.T) {
	t.Run("environment 130 рун", func(t *testing.T) {
		st, pid := setupProject(t)
		ctx := context.Background()
		env := strings.Repeat("э", 130)
		want := strings.Repeat("э", 128)

		if err := st.RecordObserved(ctx, pid, env, "v1"); err != nil {
			t.Fatalf("RecordObserved: %v", err)
		}
		rows, err := st.Recent(ctx, pid, 10)
		if err != nil {
			t.Fatalf("Recent: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("Recent = %d строк, want 1", len(rows))
		}
		if rows[0].Environment != want {
			t.Fatalf("в БД environment = %q, want первые 128 рун %q", rows[0].Environment, want)
		}

		if err := st.RecordObserved(ctx, pid, env, "v1"); err != nil {
			t.Fatalf("повтор с тем же 130-рунным env: %v", err)
		}
		rows, err = st.Recent(ctx, pid, 10)
		if err != nil {
			t.Fatalf("Recent после повтора: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("после повтора %d строк, want 1 (ключ кэша строится из capped-значения)", len(rows))
		}
	})

	t.Run("version 513 рун", func(t *testing.T) {
		st, pid := setupProject(t)
		ctx := context.Background()
		version := strings.Repeat("ю", 513)
		want := strings.Repeat("ю", 512)

		if err := st.RecordObserved(ctx, pid, "prod", version); err != nil {
			t.Fatalf("RecordObserved: %v", err)
		}
		rows, err := st.Recent(ctx, pid, 10)
		if err != nil {
			t.Fatalf("Recent: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("Recent = %d строк, want 1", len(rows))
		}
		if rows[0].Version != want {
			t.Fatalf("в БД version = %q, want первые 512 рун %q", rows[0].Version, want)
		}

		if err := st.RecordObserved(ctx, pid, "prod", version); err != nil {
			t.Fatalf("повтор с той же 513-рунной version: %v", err)
		}
		rows, err = st.Recent(ctx, pid, 10)
		if err != nil {
			t.Fatalf("Recent после повтора: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("после повтора %d строк, want 1", len(rows))
		}
	})
}

func TestRecordObservedEmptyEnvironmentIsDistinctKey(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	if err := st.RecordObserved(ctx, pid, "", "v1"); err != nil {
		t.Fatalf("RecordObserved с пустым environment: %v", err)
	}
	if err := st.RecordObserved(ctx, pid, "prod", "v1"); err != nil {
		t.Fatalf("RecordObserved с prod: %v", err)
	}

	rows, err := st.Recent(ctx, pid, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("Recent = %d строк, want 2 (пустой environment — отдельный ключ)", len(rows))
	}
	got := map[string]bool{rows[0].Environment: true, rows[1].Environment: true}
	if !got[""] || !got["prod"] {
		t.Fatalf("environments = %q и %q, want пустая и prod", rows[0].Environment, rows[1].Environment)
	}
}
