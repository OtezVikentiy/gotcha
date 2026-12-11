package profile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitflic.ru/otezvikentiy/gotcha/internal/escalation"
)

var ErrRegressionNotFound = errors.New("profile: regression not found")

type Regression struct {
	ID             int64
	ProjectID      int64
	Service        string
	ProfileType    string
	Transaction    string
	Function       string
	Status         string
	BaselineShare  float64
	PeakShare      float64
	CurrentShare   float64
	StartedAt      time.Time
	ResolvedAt     *time.Time
	InMaintenance  bool
	NotifiedOpen   bool
	NotifiedClose  bool
	AcknowledgedAt *time.Time
	AcknowledgedBy *int64
	Severity       string
}

const regressionColumns = `id, project_id, service, profile_type, transaction, function, status,
	baseline_share, peak_share, current_share, started_at, resolved_at, in_maintenance, notified_open, notified_close,
	acknowledged_at, acknowledged_by, severity`

func scanRegression(row pgx.Row) (Regression, error) {
	var r Regression
	err := row.Scan(&r.ID, &r.ProjectID, &r.Service, &r.ProfileType, &r.Transaction, &r.Function, &r.Status,
		&r.BaselineShare, &r.PeakShare, &r.CurrentShare, &r.StartedAt, &r.ResolvedAt,
		&r.InMaintenance, &r.NotifiedOpen, &r.NotifiedClose,
		&r.AcknowledgedAt, &r.AcknowledgedBy, &r.Severity)
	return r, err
}

type RegressionService struct {
	pool *pgxpool.Pool
}

func NewRegressionService(pool *pgxpool.Pool) *RegressionService {
	return &RegressionService{pool: pool}
}

// единственный открытый инцидент держит partial-индекс: из параллельных вызовов
// один INSERT проходит, остальные ловят конфликт и дочитывают победителя.
func (s *RegressionService) Open(ctx context.Context, projectID int64, service, profileType, transaction, function string, base, current float64, inMaintenance bool) (Regression, bool, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO profile_regressions (project_id, service, profile_type, transaction, function, baseline_share, peak_share, current_share, in_maintenance)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)
		ON CONFLICT (project_id, service, profile_type, transaction, function) WHERE status = 'open' DO NOTHING
		RETURNING `+regressionColumns,
		projectID, service, profileType, transaction, function, base, current, inMaintenance)
	r, err := scanRegression(row)
	if errors.Is(err, pgx.ErrNoRows) {
		existing, found, err := s.OpenFor(ctx, projectID, service, profileType, transaction, function)
		if err != nil {
			return Regression{}, false, err
		}
		if !found {
			return Regression{}, false, fmt.Errorf("profile: open regression: conflicted but no open incident")
		}
		return existing, false, nil
	}
	if err != nil {
		return Regression{}, false, fmt.Errorf("profile: open regression: %w", err)
	}
	return r, true, nil
}

func (s *RegressionService) OpenFor(ctx context.Context, projectID int64, service, profileType, transaction, function string) (Regression, bool, error) {
	row := s.pool.QueryRow(ctx,
		"SELECT "+regressionColumns+` FROM profile_regressions
		 WHERE project_id=$1 AND service=$2 AND profile_type=$3 AND transaction=$4 AND function=$5 AND status='open'`,
		projectID, service, profileType, transaction, function)
	r, err := scanRegression(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Regression{}, false, nil
	}
	if err != nil {
		return Regression{}, false, fmt.Errorf("profile: open regression for: %w", err)
	}
	return r, true, nil
}

// Без фильтра по функциям: набор нужен целиком — часть его функций могла выпасть
// из текущего top-K, и это единственный способ заметить и закрыть их регрессии.
func (s *RegressionService) OpenForService(ctx context.Context, projectID int64, service, profileType, transaction string) (map[string]Regression, error) {
	rows, err := s.pool.Query(ctx,
		"SELECT "+regressionColumns+` FROM profile_regressions
		 WHERE project_id=$1 AND service=$2 AND profile_type=$3 AND transaction=$4 AND status='open'`,
		projectID, service, profileType, transaction)
	if err != nil {
		return nil, fmt.Errorf("profile: open regressions for service: %w", err)
	}
	defer rows.Close()
	out := make(map[string]Regression)
	for rows.Next() {
		r, err := scanRegression(rows)
		if err != nil {
			return nil, fmt.Errorf("profile: open regressions for service scan: %w", err)
		}
		out[r.Function] = r
	}
	return out, rows.Err()
}

// Дополняет ActiveBuckets: замолчавший бакет из неё пропадает, и без этого
// списка его открытые регрессии никогда бы больше не оценивались.
func (s *RegressionService) OpenServices(ctx context.Context) ([]ProjectService, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT project_id, service, profile_type, transaction FROM profile_regressions WHERE status='open'`)
	if err != nil {
		return nil, fmt.Errorf("profile: open services: %w", err)
	}
	defer rows.Close()
	var out []ProjectService
	for rows.Next() {
		var ps ProjectService
		if err := rows.Scan(&ps.ProjectID, &ps.Service, &ps.Type, &ps.Transaction); err != nil {
			return nil, fmt.Errorf("profile: open services scan: %w", err)
		}
		out = append(out, ps)
	}
	return out, rows.Err()
}

func (s *RegressionService) GetByID(ctx context.Context, id int64) (Regression, bool, error) {
	row := s.pool.QueryRow(ctx, "SELECT "+regressionColumns+" FROM profile_regressions WHERE id=$1", id)
	r, err := scanRegression(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Regression{}, false, nil
	}
	if err != nil {
		return Regression{}, false, fmt.Errorf("profile: get regression by id: %w", err)
	}
	return r, true, nil
}

func (s *RegressionService) Bump(ctx context.Context, id int64, current float64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE profile_regressions SET current_share=$2, peak_share=GREATEST(peak_share,$2)
		WHERE id=$1 AND status='open'`, id, current)
	if err != nil {
		return fmt.Errorf("profile: bump regression: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRegressionNotFound
	}
	return nil
}

func (s *RegressionService) Resolve(ctx context.Context, id int64, current float64) (bool, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE profile_regressions SET status='resolved', resolved_at=now(), current_share=$2
		WHERE id=$1 AND status='open'
		RETURNING id`, id, current)
	var closedID int64
	err := row.Scan(&closedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("profile: resolve regression: %w", err)
	}
	return true, nil
}

func (s *RegressionService) MarkNotified(ctx context.Context, id int64, open bool) error {
	column := "notified_close"
	if open {
		column = "notified_open"
	}
	tag, err := s.pool.Exec(ctx, "UPDATE profile_regressions SET "+column+"=true WHERE id=$1", id)
	if err != nil {
		return fmt.Errorf("profile: mark regression notified: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrRegressionNotFound
	}
	return nil
}

// project_id в WHERE — defense-in-depth: не даёт подтвердить чужой инцидент по id.
func (s *RegressionService) Acknowledge(ctx context.Context, incidentID, projectID, userID int64) (bool, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE profile_regressions SET acknowledged_at=now(), acknowledged_by=$3
		WHERE id=$1 AND project_id=$2 AND status='open' AND acknowledged_at IS NULL
		RETURNING id`, incidentID, projectID, userID)
	var ackedID int64
	err := row.Scan(&ackedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("profile: acknowledge regression: %w", err)
	}
	return true, nil
}

// должен совпадать с incident_source 'profile' в incident_escalations.
func (s *RegressionService) Name() string { return "profile" }

// рассчитан на partial-индекс profile_regressions_esc_pending_idx.
func (s *RegressionService) OpenUnacked(ctx context.Context) ([]escalation.PendingIncident, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, project_id, started_at, severity, escalation_level
		FROM profile_regressions WHERE status = 'open' AND acknowledged_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("profile: open unacked regressions: %w", err)
	}
	defer rows.Close()
	var out []escalation.PendingIncident
	for rows.Next() {
		var p escalation.PendingIncident
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.StartedAt, &p.Severity, &p.EscalationLevel); err != nil {
			return nil, fmt.Errorf("profile: open unacked regressions scan: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// level=from — оптимистическая блокировка: false значит, другой тик уже продвинул эскалацию.
func (s *RegressionService) BumpEscalation(ctx context.Context, id int64, from int) (bool, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE profile_regressions SET escalation_level = $2 + 1, last_escalated_at = now()
		WHERE id = $1 AND escalation_level = $2
		RETURNING id`, id, from)
	var bumpedID int64
	err := row.Scan(&bumpedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("profile: bump escalation: %w", err)
	}
	return true, nil
}

// status: ""/"all" — все записи, "open"/"resolved" — фильтр.
func (s *RegressionService) List(ctx context.Context, projectID int64, status string, limit int) ([]Regression, error) {
	if limit <= 0 {
		limit = 200
	}
	q := "SELECT " + regressionColumns + " FROM profile_regressions WHERE project_id=$1"
	args := []any{projectID}
	if status == "open" || status == "resolved" {
		q += " AND status=$2"
		args = append(args, status)
	}
	q += fmt.Sprintf(" ORDER BY started_at DESC LIMIT %d", limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("profile: list regressions: %w", err)
	}
	defer rows.Close()
	var out []Regression
	for rows.Next() {
		r, err := scanRegression(rows)
		if err != nil {
			return nil, fmt.Errorf("profile: list regressions scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
