package ingest

import (
	"context"
	"errors"
	"sync"
	"testing"

	"gitflic.ru/otezvikentiy/gotcha/internal/deploy"
	"gitflic.ru/otezvikentiy/gotcha/internal/issue"
	"gitflic.ru/otezvikentiy/gotcha/internal/testenv"
	"gitflic.ru/otezvikentiy/gotcha/internal/trace"
)

type deployCall struct {
	projectID   int64
	environment string
	version     string
}

type stubDeployRecorder struct {
	mu    sync.Mutex
	calls []deployCall
	err   error
}

func (s *stubDeployRecorder) RecordObserved(_ context.Context, projectID int64, environment, version string) error {
	s.mu.Lock()
	s.calls = append(s.calls, deployCall{projectID: projectID, environment: environment, version: version})
	s.mu.Unlock()
	return s.err
}

func (s *stubDeployRecorder) recorded() []deployCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]deployCall(nil), s.calls...)
}

func deployPipeline(stub *stubDeployRecorder, fb *fakeBatcher) *Pipeline {
	return &Pipeline{
		issues:  &fakeIssueSvc{res: issue.UpsertResult{IssueID: 1}},
		batcher: fb,
		Deploy:  stub,
	}
}

func TestPipelineRecordsDeploymentOnEventRelease(t *testing.T) {
	stub := &stubDeployRecorder{}
	fb := &fakeBatcher{}
	p := deployPipeline(stub, fb)

	p.process(task{projectID: 42, orgID: 7, ev: &ParsedEvent{
		EventID: "e1", Release: "v9", Environment: "prod",
	}})

	calls := stub.recorded()
	if len(calls) != 1 {
		t.Fatalf("вызовов RecordObserved = %d, want 1: %v", len(calls), calls)
	}
	if want := (deployCall{projectID: 42, environment: "prod", version: "v9"}); calls[0] != want {
		t.Fatalf("вызов = %+v, want %+v", calls[0], want)
	}
}

func TestPipelineRecordsDeploymentOnTransactionRelease(t *testing.T) {
	stub := &stubDeployRecorder{}
	// Spans-синк не задан: транзакция дропнется сразу после хука — вызов стаба
	// доказывает, что хук идёт до ветвления tx/ev.
	p := &Pipeline{Deploy: stub}

	p.process(task{projectID: 42, orgID: 7, tx: &trace.Transaction{
		Name: "tx", TraceID: "t1", Release: "v9-tx", Environment: "staging",
	}})

	calls := stub.recorded()
	if len(calls) != 1 {
		t.Fatalf("вызовов RecordObserved = %d, want 1: %v", len(calls), calls)
	}
	if want := (deployCall{projectID: 42, environment: "staging", version: "v9-tx"}); calls[0] != want {
		t.Fatalf("вызов = %+v, want %+v", calls[0], want)
	}
}

func TestPipelineSkipsEmptyAndWhitespaceRelease(t *testing.T) {
	cases := []struct {
		name    string
		release string
	}{
		{"пустой release", ""},
		{"release только из пробелов", "  "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubDeployRecorder{}
			fb := &fakeBatcher{}
			p := deployPipeline(stub, fb)

			p.process(task{projectID: 42, ev: &ParsedEvent{
				EventID: "e1", Release: tc.release, Environment: "prod",
			}})

			if calls := stub.recorded(); len(calls) != 0 {
				t.Fatalf("вызовов RecordObserved = %d, want 0: %v", len(calls), calls)
			}
			if len(fb.evs) != 1 {
				t.Fatalf("до батчера дошло событий = %d, want 1: пропуск записи деплоя не должен трогать обработку", len(fb.evs))
			}
		})
	}
}

func TestPipelineSkipsCardinalityOverflowEnvironment(t *testing.T) {
	stub := &stubDeployRecorder{}
	fb := &fakeBatcher{}
	p := deployPipeline(stub, fb)

	p.process(task{projectID: 42, ev: &ParsedEvent{
		EventID: "e1", Release: "v9", Environment: CardinalityOverflow,
	}})

	if calls := stub.recorded(); len(calls) != 0 {
		t.Fatalf("вызовов RecordObserved = %d, want 0: %v", len(calls), calls)
	}
	if len(fb.evs) != 1 {
		t.Fatalf("до батчера дошло событий = %d, want 1", len(fb.evs))
	}
}

func TestPipelineDeployNilIsNoop(t *testing.T) {
	fb := &fakeBatcher{}
	p := &Pipeline{
		issues:  &fakeIssueSvc{res: issue.UpsertResult{IssueID: 1}},
		batcher: fb,
	}

	p.process(task{projectID: 42, ev: &ParsedEvent{
		EventID: "e1", Release: "v9", Environment: "prod",
	}})

	if len(fb.evs) != 1 {
		t.Fatalf("до батчера дошло событий = %d, want 1: без Deploy задача обязана обрабатываться как обычно", len(fb.evs))
	}
}

func TestPipelineDeployErrorDoesNotDropEvent(t *testing.T) {
	stub := &stubDeployRecorder{err: errors.New("boom")}
	fb := &fakeBatcher{}
	p := deployPipeline(stub, fb)

	p.process(task{projectID: 42, ev: &ParsedEvent{
		EventID: "e1", Release: "v9", Environment: "prod",
	}})

	if calls := stub.recorded(); len(calls) != 1 {
		t.Fatalf("вызовов RecordObserved = %d, want 1: %v", len(calls), calls)
	}
	if len(fb.evs) != 1 {
		t.Fatalf("до батчера дошло событий = %d, want 1: ошибка хука не имеет права ронять событие", len(fb.evs))
	}
}

func TestPipelineAutoDeploymentEndToEnd(t *testing.T) {
	pool := testenv.MigratedPG(t)
	ctx := context.Background()

	var orgID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO organizations (slug, name, event_quota) VALUES ('t4-pipeline-e2e', 'T4 Pipeline E2E', 0) RETURNING id").
		Scan(&orgID); err != nil {
		t.Fatalf("insert org: %v", err)
	}
	var projectID int64
	if err := pool.QueryRow(ctx,
		"INSERT INTO projects (org_id, slug, name) VALUES ($1, 't4-pipeline-e2e', 'T4 Pipeline E2E') RETURNING id", orgID).
		Scan(&projectID); err != nil {
		t.Fatalf("insert project: %v", err)
	}

	// Spans-синк не задан: транзакция дропнется после хука, для записи деплоя
	// это не важно.
	p := &Pipeline{Deploy: deploy.NewStore(pool)}
	p.process(task{projectID: projectID, orgID: orgID, tx: &trace.Transaction{
		Name: "tx", TraceID: "t-e2e", Release: "v9-e2e", Environment: "prod",
	}})

	var n int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM deployments WHERE project_id = $1", projectID).Scan(&n); err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	if n != 1 {
		t.Fatalf("строк в deployments = %d, want 1", n)
	}
	var env, version string
	if err := pool.QueryRow(ctx,
		"SELECT environment, version FROM deployments WHERE project_id = $1", projectID).
		Scan(&env, &version); err != nil {
		t.Fatalf("select deployment: %v", err)
	}
	if env != "prod" || version != "v9-e2e" {
		t.Fatalf("строка = (environment=%q, version=%q), want (prod, v9-e2e)", env, version)
	}
}
