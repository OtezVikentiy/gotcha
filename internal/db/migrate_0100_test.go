package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitflic.ru/otezvikentiy/gotcha/internal/db"
	"gitflic.ru/otezvikentiy/gotcha/internal/testenv"
)

// Дедуп существующих строк перед UNIQUE (project_id, environment, version): keeper —
// ранний deployed_at (при равенстве меньший id), url и changelog мёржатся независимо.
func TestMigrate0100DedupsDeployments(t *testing.T) {
	ctx := context.Background()
	dsn := testenv.PostgresDSN(t)
	if err := db.MigratePGTo(dsn, 99); err != nil {
		t.Fatalf("migrate to 99: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()

	var orgID, projectID int64
	mustScan(t, pool, &orgID,
		"INSERT INTO organizations (slug, name) VALUES ('m100', 'M100') RETURNING id")
	mustScan(t, pool, &projectID,
		"INSERT INTO projects (org_id, slug, name) VALUES ($1, 'm100', 'M100') RETURNING id", orgID)

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t0 := base
	t1 := base.Add(time.Hour)
	t2 := base.Add(2 * time.Hour)
	tB := base.Add(3 * time.Hour)
	tC := base.Add(4 * time.Hour)
	tDearly := base.Add(5 * time.Hour)
	tDlate := base.Add(6 * time.Hour)
	tEearly := base.Add(7 * time.Hour)
	tElate := base.Add(8 * time.Hour)
	ca0 := base.Add(-72 * time.Hour)
	ca1 := base.Add(-48 * time.Hour)
	ca2 := base.Add(-24 * time.Hour)
	caB := base.Add(-12 * time.Hour)
	caC := base.Add(-6 * time.Hour)
	caD := base.Add(-3 * time.Hour)
	caE := base.Add(-1 * time.Hour)

	const seedSQL = `
		INSERT INTO deployments (project_id, environment, version, deployed_at, url, changelog, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`

	// Ключ A: url и changelog живут в разных поздних строках-дублях.
	var a0, a1, a2 int64
	mustScan(t, pool, &a0, seedSQL, projectID, "prod", "vA", t0, "", "", ca0)
	mustScan(t, pool, &a1, seedSQL, projectID, "prod", "vA", t1, "u1", "", ca1)
	mustScan(t, pool, &a2, seedSQL, projectID, "prod", "vA", t2, "", "c2", ca2)

	// Ключ B: равные deployed_at — keeper выбирается меньшим id, url у строки с большим id.
	var b0, b1 int64
	mustScan(t, pool, &b0, seedSQL, projectID, "prod", "vB", tB, "", "", caB)
	mustScan(t, pool, &b1, seedSQL, projectID, "prod", "vB", tB, "uB", "", caB)

	// Ключ C: одиночная строка — дедуп не должен её задеть.
	var c0 int64
	mustScan(t, pool, &c0, seedSQL, projectID, "staging", "vC", tC, "uC", "", caC)

	// Ключ D: порядок id расходится с хронологией — строка с поздним deployed_at
	// (и непустым url) вставлена первой, с ранним — второй.
	var d0, d1 int64
	mustScan(t, pool, &d0, seedSQL, projectID, "prod", "vD", tDlate, "uD", "", caD)
	mustScan(t, pool, &d1, seedSQL, projectID, "prod", "vD", tDearly, "", "", caD)

	// Ключ E: url keeper'а уже равен цели мёржа, а changelog есть только в позднем
	// дубле — независимый мёрж changelog при неизменном url.
	var e0, e1 int64
	mustScan(t, pool, &e0, seedSQL, projectID, "prod", "vE", tEearly, "uE", "", caE)
	mustScan(t, pool, &e1, seedSQL, projectID, "prod", "vE", tElate, "", "cE", caE)

	if err := db.MigratePGTo(dsn, 100); err != nil {
		t.Fatalf("migrate to 100 (must survive pre-existing duplicates): %v", err)
	}

	var total int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM deployments").Scan(&total); err != nil {
		t.Fatalf("count after up: %v", err)
	}
	if total != 5 {
		t.Fatalf("строк в deployments после дедупа = %d, want 5 (по одной на ключ)", total)
	}

	var aID int64
	var aDeployed, aCreated time.Time
	var aURL, aChangelog string
	if err := pool.QueryRow(ctx,
		"SELECT id, deployed_at, url, changelog, created_at FROM deployments WHERE project_id = $1 AND environment = 'prod' AND version = 'vA'",
		projectID).
		Scan(&aID, &aDeployed, &aURL, &aChangelog, &aCreated); err != nil {
		t.Fatalf("select ключа A после up: %v", err)
	}
	if aID != a0 {
		t.Errorf("keeper ключа A: id = %d, want %d (ранний deployed_at; %d и %d удалены)", aID, a0, a1, a2)
	}
	if !aDeployed.Equal(t0) {
		t.Errorf("deployed_at ключа A = %s, want %s (время keeper'а)", aDeployed, t0)
	}
	if aURL != "u1" {
		t.Errorf("url ключа A = %q, want u1 (первое непустое в порядке (deployed_at, id))", aURL)
	}
	if aChangelog != "c2" {
		t.Errorf("changelog ключа A = %q, want c2 (мёржится независимо от url)", aChangelog)
	}
	if !aCreated.Equal(ca0) {
		t.Errorf("created_at ключа A = %s, want %s (остаётся keeper'а)", aCreated, ca0)
	}

	var bID int64
	var bURL string
	if err := pool.QueryRow(ctx,
		"SELECT id, url FROM deployments WHERE project_id = $1 AND environment = 'prod' AND version = 'vB'",
		projectID).
		Scan(&bID, &bURL); err != nil {
		t.Fatalf("select ключа B после up: %v", err)
	}
	if bID != b0 {
		t.Errorf("keeper ключа B: id = %d, want %d (равные deployed_at → меньший id; %d удалён)", bID, b0, b1)
	}
	if bURL != "uB" {
		t.Errorf("url ключа B = %q, want uB (перенесён из строки с большим id)", bURL)
	}

	var cURL string
	var cDeployed, cCreated time.Time
	if err := pool.QueryRow(ctx,
		"SELECT url, deployed_at, created_at FROM deployments WHERE id = $1", c0).
		Scan(&cURL, &cDeployed, &cCreated); err != nil {
		t.Fatalf("select ключа C после up: %v", err)
	}
	if cURL != "uC" || !cDeployed.Equal(tC) || !cCreated.Equal(caC) {
		t.Errorf("одиночная строка C изменилась: url=%q deployed_at=%s created_at=%s, want uC/%s/%s",
			cURL, cDeployed, cCreated, tC, caC)
	}

	var dID int64
	var dDeployed time.Time
	var dURL string
	if err := pool.QueryRow(ctx,
		"SELECT id, deployed_at, url FROM deployments WHERE project_id = $1 AND environment = 'prod' AND version = 'vD'",
		projectID).
		Scan(&dID, &dDeployed, &dURL); err != nil {
		t.Fatalf("select ключа D после up: %v", err)
	}
	if dID != d1 {
		t.Errorf("keeper ключа D: id = %d, want %d (ранний deployed_at важнее меньшего id %d)", dID, d1, d0)
	}
	if !dDeployed.Equal(tDearly) {
		t.Errorf("deployed_at ключа D = %s, want %s (время keeper'а — раннее, не первой вставки)", dDeployed, tDearly)
	}
	if dURL != "uD" {
		t.Errorf("url ключа D = %q, want uD (перенесён из строки с поздним deployed_at)", dURL)
	}

	var eID int64
	var eURL, eChangelog string
	if err := pool.QueryRow(ctx,
		"SELECT id, url, changelog FROM deployments WHERE project_id = $1 AND environment = 'prod' AND version = 'vE'",
		projectID).
		Scan(&eID, &eURL, &eChangelog); err != nil {
		t.Fatalf("select ключа E после up: %v", err)
	}
	if eID != e0 {
		t.Errorf("keeper ключа E: id = %d, want %d (ранний deployed_at; %d удалён)", eID, e0, e1)
	}
	if eURL != "uE" {
		t.Errorf("url ключа E = %q, want uE (собственный непустой url keeper'а — первое непустое в порядке (deployed_at, id))", eURL)
	}
	if eChangelog != "cE" {
		t.Errorf("changelog ключа E = %q, want cE (мёржен из позднего дубля независимо от неизменного url)", eChangelog)
	}

	if _, err := pool.Exec(ctx,
		"INSERT INTO deployments (project_id, environment, version, deployed_at) VALUES ($1, 'prod', 'vA', $2)",
		projectID, base.Add(9*time.Hour)); err == nil {
		t.Fatal("повторный INSERT ключа A прошёл после up, want unique-violation")
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
			t.Fatalf("ошибка повторного INSERT ключа A = %v, want unique_violation (23505)", err)
		}
	}

	if err := db.MigratePGTo(dsn, 99); err != nil {
		t.Fatalf("migrate down to 99: %v", err)
	}

	var indexExists bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE tablename = 'deployments' AND indexname = 'deployments_project_env_version_uidx'
		)`).Scan(&indexExists); err != nil {
		t.Fatalf("check index after down: %v", err)
	}
	if indexExists {
		t.Error("индекс deployments_project_env_version_uidx пережил откат 0100")
	}

	if err := pool.QueryRow(ctx, "SELECT count(*) FROM deployments").Scan(&total); err != nil {
		t.Fatalf("count after down: %v", err)
	}
	if total != 5 {
		t.Errorf("строк в deployments после down = %d, want 5 (дедуп необратим, дубли не воскресли)", total)
	}
}
