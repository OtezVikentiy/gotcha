package profile_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"gitflic.ru/otezvikentiy/gotcha/internal/profile"
	"gitflic.ru/otezvikentiy/gotcha/internal/testenv"
)

const (
	mixshiftCLI    = "app:queue:run-item"
	mixshiftFPM    = "rpc"
	mixshiftHot    = "bootstrap.php:7"
	mixshiftFiller = "handler.php:1"
)

// сеет n строк весом 1 каждая в бакет service="" с явной транзакцией:
// MinSamples гейтит число строк окна, а не сумму веса.
func seedTxSample(t *testing.T, ch driver.Conn, projectID int64, tx, leaf string, n uint64, ago time.Duration) {
	t.Helper()
	if n == 0 {
		return
	}
	ctx := context.Background()
	ts := time.Now().UTC().Add(-ago)
	batch, err := ch.PrepareBatch(ctx, `INSERT INTO profile_samples
		(project_id,profile_type,service,environment,transaction,platform,ts,stack,value,trace_id)`)
	if err != nil {
		t.Fatalf("seed prepare batch: %v", err)
	}
	stack := []string{"root", leaf}
	for i := uint64(0); i < n; i++ {
		if err := batch.Append(uint64(projectID), "cpu", "", "", tx, "go", ts, stack, uint64(1), ""); err != nil {
			t.Fatalf("seed append: %v", err)
		}
	}
	if err := batch.Send(); err != nil {
		t.Fatalf("seed send: %v", err)
	}
}

// leaf="" считает все строки бакета (знаменатель доли).
func countTxRows(t *testing.T, ch driver.Conn, projectID int64, tx, leaf string, from, to time.Time) uint64 {
	t.Helper()
	q := `SELECT count() FROM profile_samples
		WHERE project_id = ? AND service = '' AND profile_type = 'cpu' AND transaction = ? AND ts >= ? AND ts < ?`
	args := []any{uint64(projectID), tx, from, to}
	if leaf != "" {
		q += ` AND arrayElement(stack, -1) = ?`
		args = append(args, leaf)
	}
	var n uint64
	if err := ch.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// Сдвиг вечернего трафика в сторону CLI-воркера: веса транзакций меняются,
// доли функций внутри каждой транзакции — нет. Агрегатная доля bootstrap
// растёт с 1.6% до 5.32% (3.3x) только за счёт смешения транзакций.
func TestRegressionEvaluatorMixShiftDoesNotOpenIncident(t *testing.T) {
	if testing.Short() {
		t.Skip("requires containers")
	}
	pool := testenv.MigratedPG(t)
	ch := testenv.MigratedCH(t)
	ctx := context.Background()
	pid := seedProject(t, pool)

	now := time.Now().UTC()
	recentFrom := now.Add(-time.Hour)
	recentTo := now.Add(time.Minute)
	baseFrom := now.AddDate(0, 0, -7)

	// База: два дня по 10000 строк — CLI 1000 (bootstrap 70 = 7%),
	// RPC 9000 (bootstrap 90 = 1%), агрегатно за день 1.6%.
	for _, ago := range []time.Duration{24 * time.Hour, 48 * time.Hour} {
		seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 70, ago)
		seedTxSample(t, ch, pid, mixshiftCLI, mixshiftFiller, 930, ago)
		seedTxSample(t, ch, pid, mixshiftFPM, mixshiftHot, 90, ago)
		seedTxSample(t, ch, pid, mixshiftFPM, mixshiftFiller, 8910, ago)
	}
	// Recent-час: CLI 28800 строк (bootstrap 2016 = 7%), RPC 11200 (bootstrap 112 = 1%).
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 2016, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftFiller, 26784, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftHot, 112, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftFiller, 11088, 5*time.Minute)

	cliRecentBoot := countTxRows(t, ch, pid, mixshiftCLI, mixshiftHot, recentFrom, recentTo)
	cliBaseBoot := countTxRows(t, ch, pid, mixshiftCLI, mixshiftHot, baseFrom, recentFrom)
	fpmRecentBoot := countTxRows(t, ch, pid, mixshiftFPM, mixshiftHot, recentFrom, recentTo)
	fpmBaseBoot := countTxRows(t, ch, pid, mixshiftFPM, mixshiftHot, baseFrom, recentFrom)
	if cliRecentBoot != 2016 || cliBaseBoot != 140 {
		t.Fatalf("CLI bootstrap = recent %d / base %d, want 2016 / 140", cliRecentBoot, cliBaseBoot)
	}
	if fpmRecentBoot != 112 || fpmBaseBoot != 180 {
		t.Fatalf("RPC bootstrap = recent %d / base %d, want 112 / 180", fpmRecentBoot, fpmBaseBoot)
	}

	cliRecentTotal := countTxRows(t, ch, pid, mixshiftCLI, "", recentFrom, recentTo)
	cliBaseTotal := countTxRows(t, ch, pid, mixshiftCLI, "", baseFrom, recentFrom)
	fpmRecentTotal := countTxRows(t, ch, pid, mixshiftFPM, "", recentFrom, recentTo)
	fpmBaseTotal := countTxRows(t, ch, pid, mixshiftFPM, "", baseFrom, recentFrom)

	// Внутри транзакции доля bootstrap не изменилась: ratio recent/base = 1.0.
	cliRatio := float64(cliRecentBoot*cliBaseTotal) / float64(cliBaseBoot*cliRecentTotal)
	fpmRatio := float64(fpmRecentBoot*fpmBaseTotal) / float64(fpmBaseBoot*fpmRecentTotal)
	if math.Abs(cliRatio-1) > 1e-9 || math.Abs(fpmRatio-1) > 1e-9 {
		t.Fatalf("ratio долей внутри транзакций = CLI %v / RPC %v, want 1.0/1.0 — сид меняет доли, а не веса", cliRatio, fpmRatio)
	}

	// Условие ложного срабатывания старого агрегатного детектора: после смешения
	// транзакций агрегатная доля проходит MinSamples (100), ShareFloor (0.05) и 1.5x базы.
	aggRecentBoot := cliRecentBoot + fpmRecentBoot
	aggBaseBoot := cliBaseBoot + fpmBaseBoot
	aggRecentShare := float64(aggRecentBoot) / float64(cliRecentTotal+fpmRecentTotal)
	aggBaseShare := float64(aggBaseBoot) / float64(cliBaseTotal+fpmBaseTotal)
	if aggRecentBoot < 100 || aggBaseBoot < 100 {
		t.Fatalf("агрегатные samples bootstrap = recent %d / base %d, оба want >= 100", aggRecentBoot, aggBaseBoot)
	}
	if aggRecentShare < 0.05 {
		t.Fatalf("агрегатная recent-доля = %v, want >= 0.05 (ShareFloor)", aggRecentShare)
	}
	if aggRecentShare <= aggBaseShare*1.5 {
		t.Fatalf("агрегатная recent-доля = %v, want > 1.5x базы %v", aggRecentShare, aggBaseShare)
	}

	eval := &profile.RegressionEvaluator{
		Query: profile.NewQuery(ch), Regressions: profile.NewRegressionService(pool),
		Interval: time.Hour, Config: profile.DefaultProfileRegressionConfig(),
	}
	eval.Tick(ctx)

	open, err := eval.Regressions.List(ctx, pid, "open", 200)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, r := range open {
		t.Errorf("открыт ложный инцидент: service=%q type=%q function=%q base=%.4f current=%.4f — детектор смешал транзакции в одну корзину",
			r.Service, r.ProfileType, r.Function, r.BaselineShare, r.CurrentShare)
	}
	if len(open) != 0 {
		t.Fatalf("сдвиг весов транзакций без роста долей внутри них открыл %d инцидент(ов), want 0", len(open))
	}
}

// Обратная проверка к mix-shift: настоящий рост доли функции внутри своей
// транзакции по-прежнему открывает инцидент, обновляется Bump'ом и закрывается
// Resolve'ом после восстановления.
func TestRegressionEvaluatorRealRegressionWithinTransactionOpens(t *testing.T) {
	if testing.Short() {
		t.Skip("requires containers")
	}
	pool := testenv.MigratedPG(t)
	ch := testenv.MigratedCH(t)
	ctx := context.Background()
	pid := seedProject(t, pool)

	// База как в mix-shift: CLI bootstrap 7%, RPC 1%, два дня.
	seedBaseline := func() {
		for _, ago := range []time.Duration{24 * time.Hour, 48 * time.Hour} {
			seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 70, ago)
			seedTxSample(t, ch, pid, mixshiftCLI, mixshiftFiller, 930, ago)
			seedTxSample(t, ch, pid, mixshiftFPM, mixshiftHot, 90, ago)
			seedTxSample(t, ch, pid, mixshiftFPM, mixshiftFiller, 8910, ago)
		}
	}
	seedBaseline()
	// Recent-окно: CLI bootstrap 5760/28800 = 20% (2.86x базы), RPC без изменений.
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 5760, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftFiller, 23040, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftHot, 112, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftFiller, 11088, 5*time.Minute)

	now := time.Now().UTC()
	recentFrom := now.Add(-time.Hour)
	recentTo := now.Add(time.Minute)
	baseFrom := now.AddDate(0, 0, -7)
	cliBoot := countTxRows(t, ch, pid, mixshiftCLI, mixshiftHot, recentFrom, recentTo)
	cliTotal := countTxRows(t, ch, pid, mixshiftCLI, "", recentFrom, recentTo)
	cliBaseBoot := countTxRows(t, ch, pid, mixshiftCLI, mixshiftHot, baseFrom, recentFrom)
	cliBaseTotal := countTxRows(t, ch, pid, mixshiftCLI, "", baseFrom, recentFrom)
	if cliBoot != 5760 || cliTotal != 28800 || cliBaseBoot != 140 || cliBaseTotal != 2000 {
		t.Fatalf("сид: recent %d/%d base %d/%d, want 5760/28800 и 140/2000", cliBoot, cliTotal, cliBaseBoot, cliBaseTotal)
	}
	if cliBoot*cliBaseTotal*10 <= cliBaseBoot*cliTotal*15 {
		t.Fatalf("сид не даёт роста доли >1.5x: recent %d/%d vs base %d/%d", cliBoot, cliTotal, cliBaseBoot, cliBaseTotal)
	}

	eval := &profile.RegressionEvaluator{
		Query: profile.NewQuery(ch), Regressions: profile.NewRegressionService(pool),
		Interval: time.Hour, Config: profile.DefaultProfileRegressionConfig(),
	}
	eval.Tick(ctx)

	open, err := eval.Regressions.List(ctx, pid, "open", 200)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(open) != 1 {
		t.Fatalf("после первого тика open = %d, want 1 (только CLI bootstrap): %+v", len(open), open)
	}
	r := open[0]
	if r.Function != mixshiftHot || r.Transaction != mixshiftCLI || r.Service != "" || r.ProfileType != "cpu" {
		t.Fatalf("открыта регрессия не того бакета %+v, want function=%q transaction=%q", r, mixshiftHot, mixshiftCLI)
	}
	if math.Abs(r.BaselineShare-0.07) > 1e-9 || math.Abs(r.CurrentShare-0.2) > 1e-9 {
		t.Fatalf("доли = base %.4f current %.4f, want 0.07 / 0.20", r.BaselineShare, r.CurrentShare)
	}

	// Повторный рост: второй инцидент не создаётся, обновляется доля текущего (Bump).
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 1920, 5*time.Minute)
	eval.Tick(ctx)
	open, err = eval.Regressions.List(ctx, pid, "open", 200)
	if err != nil {
		t.Fatalf("list after bump: %v", err)
	}
	if len(open) != 1 {
		t.Fatalf("после bump open = %d, want 1: %+v", len(open), open)
	}
	if open[0].ID != r.ID {
		t.Fatalf("bump создал новый инцидент %d вместо обновления %d", open[0].ID, r.ID)
	}
	if math.Abs(open[0].CurrentShare-0.25) > 1e-9 {
		t.Fatalf("current после bump = %.4f, want 0.25 (7680/30720)", open[0].CurrentShare)
	}

	// Восстановление: доля внутри транзакции вернулась к базовой — инцидент закрывается.
	if err := ch.Exec(ctx, "TRUNCATE TABLE profile_samples"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	seedBaseline()
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftHot, 2016, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftCLI, mixshiftFiller, 26784, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftHot, 112, 5*time.Minute)
	seedTxSample(t, ch, pid, mixshiftFPM, mixshiftFiller, 11088, 5*time.Minute)
	eval.Tick(ctx)
	open, err = eval.Regressions.List(ctx, pid, "open", 200)
	if err != nil {
		t.Fatalf("list after recovery: %v", err)
	}
	if len(open) != 0 {
		t.Fatalf("после восстановления open = %d, want 0: %+v", len(open), open)
	}
}
