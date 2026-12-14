package deploy_test

import (
	"context"
	"testing"
	"time"

	"gitflic.ru/otezvikentiy/gotcha/internal/deploy"
)

func recentOne(t *testing.T, st *deploy.Store, pid int64) deploy.Deployment {
	t.Helper()
	rows, err := st.Recent(context.Background(), pid, 10)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("строк в БД = %d, want 1", len(rows))
	}
	return rows[0]
}

func TestRecordRepeatWithoutTimeKeepsDeployedAt(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	first, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.1.0", Environment: "prod", DeployedAt: t0})
	if err != nil {
		t.Fatalf("Record с явным временем: %v", err)
	}

	second, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.1.0", Environment: "prod"})
	if err != nil {
		t.Fatalf("повторный Record без времени: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("повторный Record вернул id=%d, want существующий %d", second.ID, first.ID)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("повторный Record вернул created_at=%v, want исходный %v", second.CreatedAt, first.CreatedAt)
	}

	row := recentOne(t, st, pid)
	if !row.DeployedAt.Equal(t0) {
		t.Fatalf("deployed_at = %v, want сохранённый %v: повтор без времени не двигает маркер", row.DeployedAt, t0)
	}
}

func TestRecordEnrichesEmptyURLChangelog(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.2.0", Environment: "prod", DeployedAt: t0}); err != nil {
		t.Fatalf("Record с пустыми url/changelog: %v", err)
	}

	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.2.0", Environment: "prod", URL: "https://ci/9", Changelog: "fix: x"}); err != nil {
		t.Fatalf("Record с url/changelog: %v", err)
	}
	row := recentOne(t, st, pid)
	if row.URL != "https://ci/9" || row.Changelog != "fix: x" {
		t.Fatalf("после дополнения url=%q changelog=%q, want %q/%q", row.URL, row.Changelog, "https://ci/9", "fix: x")
	}
	if !row.DeployedAt.Equal(t0) {
		t.Fatalf("дополнение url/changelog сдвинуло deployed_at на %v, want %v", row.DeployedAt, t0)
	}

	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.2.0", Environment: "prod"}); err != nil {
		t.Fatalf("повторный Record с пустыми url/changelog: %v", err)
	}
	row = recentOne(t, st, pid)
	if row.URL != "https://ci/9" || row.Changelog != "fix: x" {
		t.Fatalf("пустой повтор затёр url=%q changelog=%q, want сохранение %q/%q", row.URL, row.Changelog, "https://ci/9", "fix: x")
	}
	if !row.DeployedAt.Equal(t0) {
		t.Fatalf("пустой повтор сдвинул deployed_at на %v, want %v", row.DeployedAt, t0)
	}
}

func TestRecordExplicitTimeUpdates(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	t0 := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	t1 := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.3.0", Environment: "prod", DeployedAt: t0}); err != nil {
		t.Fatalf("Record с T0: %v", err)
	}

	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.3.0", Environment: "prod", DeployedAt: t1}); err != nil {
		t.Fatalf("Record с явным T1: %v", err)
	}
	row := recentOne(t, st, pid)
	if !row.DeployedAt.Equal(t1) {
		t.Fatalf("deployed_at = %v, want обновлённый явным %v", row.DeployedAt, t1)
	}
}

func TestRecordFirstInsertDefaultsNow(t *testing.T) {
	st, pid := setupProject(t)
	ctx := context.Background()

	if _, err := st.Record(ctx, pid, deploy.Deployment{Version: "v9.4.0", Environment: "prod"}); err != nil {
		t.Fatalf("Record без времени на новом ключе: %v", err)
	}
	row := recentOne(t, st, pid)
	now := time.Now().UTC()
	if d := now.Sub(row.DeployedAt); d < -5*time.Second || d > 5*time.Second {
		t.Fatalf("deployed_at = %v, want now±5s (%v)", row.DeployedAt, now)
	}
}
