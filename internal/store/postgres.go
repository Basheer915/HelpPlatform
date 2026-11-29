package store

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"helpplatform/internal/automation"
	"helpplatform/internal/model"
)

type Store struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin schema migration: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(74120931)`); err != nil {
		return fmt.Errorf("lock schema migration: %w", err)
	}
	statements := []string{
		`
		CREATE TABLE IF NOT EXISTS tickets (
			id UUID PRIMARY KEY,
			customer_name TEXT NOT NULL,
			email TEXT NOT NULL,
			subject TEXT NOT NULL,
			description TEXT NOT NULL,
			category TEXT NOT NULL DEFAULT 'pending',
			priority TEXT NOT NULL DEFAULT 'normal',
			status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'in_progress', 'resolved')),
			assigned_team TEXT NOT NULL DEFAULT 'unassigned',
			automation_complete BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS tickets_created_at_idx ON tickets (created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS tickets_status_idx ON tickets (status)`,
		`CREATE INDEX IF NOT EXISTS tickets_pending_automation_idx ON tickets (created_at) WHERE automation_complete = FALSE`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("create ticket schema: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	return nil
}

func (s *Store) Create(ctx context.Context, input model.CreateTicket) (model.Ticket, error) {
	id, err := newUUID()
	if err != nil {
		return model.Ticket{}, fmt.Errorf("generate ticket ID: %w", err)
	}
	row := s.db.QueryRow(ctx, `
		INSERT INTO tickets (id, customer_name, email, subject, description)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, customer_name, email, subject, description, category, priority, status,
			assigned_team, automation_complete, created_at, updated_at`,
		id, input.CustomerName, input.Email, input.Subject, input.Description,
	)
	ticket, err := scanTicket(row)
	if err != nil {
		return model.Ticket{}, fmt.Errorf("create ticket: %w", err)
	}
	return ticket, nil
}

func (s *Store) Get(ctx context.Context, id string) (model.Ticket, error) {
	return scanTicket(s.db.QueryRow(ctx, ticketSelect+` WHERE id = $1`, id))
}

func (s *Store) List(ctx context.Context, status string, limit int) ([]model.Ticket, error) {
	query := ticketSelect
	args := []any{}
	if status != "" {
		query += ` WHERE status = $1`
		args = append(args, status)
	}
	query += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	defer rows.Close()
	tickets := make([]model.Ticket, 0)
	for rows.Next() {
		ticket, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("read ticket: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tickets: %w", err)
	}
	return tickets, nil
}

func (s *Store) SetStatus(ctx context.Context, id, status string) (model.Ticket, error) {
	return scanTicket(s.db.QueryRow(ctx, `
		UPDATE tickets SET status = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, customer_name, email, subject, description, category, priority, status,
			assigned_team, automation_complete, created_at, updated_at`,
		id, status,
	))
}

func (s *Store) PendingAutomation(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text FROM tickets
		WHERE automation_complete = FALSE
		ORDER BY created_at
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("find tickets awaiting automation: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("read pending ticket ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pending tickets: %w", err)
	}
	return ids, nil
}

func (s *Store) Automate(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin ticket automation: %w", err)
	}
	defer tx.Rollback(ctx)

	var subject, description string
	err = tx.QueryRow(ctx, `
		SELECT subject, description FROM tickets
		WHERE id = $1 AND automation_complete = FALSE
		FOR UPDATE`, id).Scan(&subject, &description)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return fmt.Errorf("load ticket for automation: %w", err)
	}
	classification := automation.Classify(subject, description)
	_, err = tx.Exec(ctx, `
		UPDATE tickets SET category = $2, priority = $3, assigned_team = $4,
			automation_complete = TRUE, updated_at = NOW()
		WHERE id = $1`,
		id, classification.Category, classification.Priority, classification.Team,
	)
	if err != nil {
		return fmt.Errorf("apply ticket automation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit ticket automation: %w", err)
	}
	return nil
}

const ticketSelect = `SELECT id, customer_name, email, subject, description, category, priority, status,
	assigned_team, automation_complete, created_at, updated_at FROM tickets`

type scanner interface {
	Scan(dest ...any) error
}

func scanTicket(row scanner) (model.Ticket, error) {
	var ticket model.Ticket
	err := row.Scan(
		&ticket.ID, &ticket.CustomerName, &ticket.Email, &ticket.Subject, &ticket.Description,
		&ticket.Category, &ticket.Priority, &ticket.Status, &ticket.AssignedTeam,
		&ticket.AutomationComplete, &ticket.CreatedAt, &ticket.UpdatedAt,
	)
	return ticket, err
}

func newUUID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	hex := fmt.Sprintf("%x", id)
	return strings.Join([]string{hex[:8], hex[8:12], hex[12:16], hex[16:20], hex[20:]}, "-"), nil
}
