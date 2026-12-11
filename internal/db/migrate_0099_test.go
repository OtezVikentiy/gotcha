package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"gitflic.ru/otezvikentiy/gotcha/internal/db"
	"gitflic.ru/otezvikentiy/gotcha/internal/testenv"
)

// Открытые до апгрейда инциденты посчитаны по смешанным транзакциям: апгрейд
// закрывает их, иначе старый ключ заблокировал бы потранзакционные инциденты
// той же функции. Даунгрейд из двух открытых той же функции оставляет одну.
func TestMigrate0099ProfileRegressionsTransaction(t *testing.T) {
	ctx := context.Background()
	dsn := testenv.PostgresDSN(t)
	if err := db.MigratePGTo(dsn, 98); err != nil {
		t.Fatalf("migrate to 98: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	var orgID, projectID, openID int64
	mustScan(t, pool, &orgID,
		"INSERT INTO organizations (slug, name) VALUES ('m99', 'M99') RETURNING id")
	mustScan(t, pool, &projectID,
		"INSERT INTO projects (org_id, slug, name) VALUES ($1, 'm99', 'M99') RETURNING id", orgID)
	mustScan(t, pool, &openID, `
		INSERT INTO profile_regressions (project_id, service, profile_type, function, baseline_share, peak_share, current_share)
		VALUES ($1, 'api', 'cpu', 'boot()', 0.01, 0.09, 0.09) RETURNING id`, projectID)

	if err := db.MigratePGTo(dsn, 99); err != nil {
		t.Fatalf("migrate to 99: %v", err)
	}

	var status, transaction string
	var resolvedAt *time.Time
	if err := pool.QueryRow(ctx,
		"SELECT status, resolved_at, transaction FROM profile_regressions WHERE id = $1", openID).
		Scan(&status, &resolvedAt, &transaction); err != nil {
		t.Fatalf("select after up: %v", err)
	}
	if status != "resolved" {
		t.Errorf("status после up = %q, want resolved", status)
	}
	if resolvedAt == nil {
		t.Error("resolved_at после up = NULL, want непустой")
	}
	if transaction != "" {
		t.Errorf("transaction после up = %q, want пустая строка", transaction)
	}

	var firstID, secondID int64
	mustScan(t, pool, &firstID, `
		INSERT INTO profile_regressions (project_id, service, profile_type, transaction, function, baseline_share, peak_share, current_share)
		VALUES ($1, 'api', 'cpu', 'tx-a', 'boot()', 0.01, 0.09, 0.09) RETURNING id`, projectID)
	mustScan(t, pool, &secondID, `
		INSERT INTO profile_regressions (project_id, service, profile_type, transaction, function, baseline_share, peak_share, current_share)
		VALUES ($1, 'api', 'cpu', 'tx-b', 'boot()', 0.01, 0.09, 0.09) RETURNING id`, projectID)

	if err := db.MigratePGTo(dsn, 98); err != nil {
		t.Fatalf("migrate down to 98: %v", err)
	}

	var openCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM profile_regressions
		WHERE project_id = $1 AND function = 'boot()' AND status = 'open'`, projectID).
		Scan(&openCount); err != nil {
		t.Fatalf("count open after down: %v", err)
	}
	if openCount != 1 {
		t.Fatalf("открытых инцидентов после down = %d, want 1", openCount)
	}
	var survivorID int64
	if err := pool.QueryRow(ctx, `
		SELECT id FROM profile_regressions
		WHERE project_id = $1 AND function = 'boot()' AND status = 'open'`, projectID).
		Scan(&survivorID); err != nil {
		t.Fatalf("select survivor after down: %v", err)
	}
	if survivorID != firstID {
		t.Errorf("выживший открытый id = %d, want %d (минимальный)", survivorID, firstID)
	}
	var secondStatus string
	if err := pool.QueryRow(ctx,
		"SELECT status FROM profile_regressions WHERE id = $1", secondID).Scan(&secondStatus); err != nil {
		t.Fatalf("select second after down: %v", err)
	}
	if secondStatus != "resolved" {
		t.Errorf("статус второго инцидента после down = %q, want resolved", secondStatus)
	}
	var leftover string
	if err := pool.QueryRow(ctx,
		"SELECT transaction FROM profile_regressions WHERE id = $1", firstID).Scan(&leftover); err == nil {
		t.Error("колонка transaction пережила down")
	}
}
