package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"taskflow/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TaskRepo struct {
	pool *pgxpool.Pool
}

func NewTaskRepo(pool *pgxpool.Pool) *TaskRepo {
	return &TaskRepo{pool: pool}
}

type TaskFilters struct {
	Status     string
	AssigneeID string
}

func (r *TaskRepo) ListByProject(ctx context.Context, projectID uuid.UUID, f TaskFilters) ([]*model.Task, error) {
	query := `SELECT id, title, description, status, priority, project_id,
	                 assignee_id, creator_id, due_date, created_at, updated_at
	          FROM tasks WHERE project_id = $1`
	args := []any{[16]byte(projectID)}
	idx := 2

	if f.Status != "" {
		query += fmt.Sprintf(" AND status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	if f.AssigneeID != "" {
		parsed, err := uuid.Parse(f.AssigneeID)
		if err == nil {
			query += fmt.Sprintf(" AND assignee_id = $%d", idx)
			args = append(args, [16]byte(parsed))
			idx++
		}
	}
	query += " ORDER BY created_at DESC"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("TaskRepo.ListByProject: %w", err)
	}
	defer rows.Close()

	var tasks []*model.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []*model.Task{}
	}
	return tasks, rows.Err()
}

func (r *TaskRepo) Create(ctx context.Context, projectID, creatorID uuid.UUID,
	title, description, status, priority string,
	assigneeID *uuid.UUID, dueDate *time.Time,
) (*model.Task, error) {
	var pgAssigneeID pgtype.UUID
	if assigneeID != nil {
		pgAssigneeID = pgtype.UUID{Bytes: [16]byte(*assigneeID), Valid: true}
	}

	var pgDueDate pgtype.Date
	if dueDate != nil {
		pgDueDate = pgtype.Date{Time: *dueDate, Valid: true}
	}

	t := &model.Task{}
	var rawID, rawProjectID, rawCreatorID [16]byte
	var rawAssigneeID pgtype.UUID
	var rawDueDate pgtype.Date

	err := r.pool.QueryRow(ctx,
		`INSERT INTO tasks (title, description, status, priority, project_id, assignee_id, creator_id, due_date)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 RETURNING id, title, description, status, priority, project_id,
		           assignee_id, creator_id, due_date, created_at, updated_at`,
		title, description, status, priority,
		[16]byte(projectID), pgAssigneeID, [16]byte(creatorID), pgDueDate,
	).Scan(
		&rawID, &t.Title, &t.Description, &t.Status, &t.Priority,
		&rawProjectID, &rawAssigneeID, &rawCreatorID, &rawDueDate,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("TaskRepo.Create: %w", err)
	}

	t.ID = uuid.UUID(rawID)
	t.ProjectID = uuid.UUID(rawProjectID)
	t.CreatorID = uuid.UUID(rawCreatorID)
	if rawAssigneeID.Valid {
		uid := uuid.UUID(rawAssigneeID.Bytes)
		t.AssigneeID = &uid
	}
	if rawDueDate.Valid {
		t.DueDate = &rawDueDate.Time
	}
	return t, nil
}

type UpdateTaskInput struct {
	Title       *string
	Description *string
	Status      *string
	Priority    *string
	AssigneeID  *uuid.UUID
	ClearAssign bool
	DueDate     *time.Time
	ClearDue    bool
}

func (r *TaskRepo) Update(ctx context.Context, id uuid.UUID, in UpdateTaskInput) (*model.Task, error) {
	setClauses := []string{}
	args := []any{[16]byte(id)}
	idx := 2

	if in.Title != nil {
		setClauses = append(setClauses, fmt.Sprintf("title = $%d", idx))
		args = append(args, *in.Title)
		idx++
	}
	if in.Description != nil {
		setClauses = append(setClauses, fmt.Sprintf("description = $%d", idx))
		args = append(args, *in.Description)
		idx++
	}
	if in.Status != nil {
		setClauses = append(setClauses, fmt.Sprintf("status = $%d", idx))
		args = append(args, *in.Status)
		idx++
	}
	if in.Priority != nil {
		setClauses = append(setClauses, fmt.Sprintf("priority = $%d", idx))
		args = append(args, *in.Priority)
		idx++
	}
	if in.ClearAssign {
		setClauses = append(setClauses, "assignee_id = NULL")
	} else if in.AssigneeID != nil {
		setClauses = append(setClauses, fmt.Sprintf("assignee_id = $%d", idx))
		args = append(args, [16]byte(*in.AssigneeID))
		idx++
	}
	if in.ClearDue {
		setClauses = append(setClauses, "due_date = NULL")
	} else if in.DueDate != nil {
		setClauses = append(setClauses, fmt.Sprintf("due_date = $%d", idx))
		args = append(args, *in.DueDate)
		idx++
	}

	if len(setClauses) == 0 {
		return r.GetByID(ctx, id)
	}
	setClauses = append(setClauses, "updated_at = NOW()")

	query := fmt.Sprintf(
		`UPDATE tasks SET %s WHERE id = $1
		 RETURNING id, title, description, status, priority, project_id,
		           assignee_id, creator_id, due_date, created_at, updated_at`,
		strings.Join(setClauses, ", "),
	)

	row, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("TaskRepo.Update query: %w", err)
	}
	defer row.Close()

	if !row.Next() {
		return nil, ErrNotFound
	}
	return scanTask(row)
}

func (r *TaskRepo) GetByID(ctx context.Context, id uuid.UUID) (*model.Task, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, title, description, status, priority, project_id,
		        assignee_id, creator_id, due_date, created_at, updated_at
		 FROM tasks WHERE id = $1`,
		[16]byte(id),
	)
	if err != nil {
		return nil, fmt.Errorf("TaskRepo.GetByID: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, ErrNotFound
	}
	return scanTask(rows)
}

func (r *TaskRepo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM tasks WHERE id = $1`, [16]byte(id))
	if err != nil {
		return fmt.Errorf("TaskRepo.Delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func scanTask(rows pgx.Rows) (*model.Task, error) {
	t := &model.Task{}
	var rawID, rawProjectID, rawCreatorID [16]byte
	var rawAssigneeID pgtype.UUID
	var rawDueDate pgtype.Date

	if err := rows.Scan(
		&rawID, &t.Title, &t.Description, &t.Status, &t.Priority,
		&rawProjectID, &rawAssigneeID, &rawCreatorID, &rawDueDate,
		&t.CreatedAt, &t.UpdatedAt,
	); err != nil {
		return nil, fmt.Errorf("scanTask: %w", err)
	}

	t.ID = uuid.UUID(rawID)
	t.ProjectID = uuid.UUID(rawProjectID)
	t.CreatorID = uuid.UUID(rawCreatorID)
	if rawAssigneeID.Valid {
		uid := uuid.UUID(rawAssigneeID.Bytes)
		t.AssigneeID = &uid
	}
	if rawDueDate.Valid {
		t.DueDate = &rawDueDate.Time
	}
	return t, nil
}

func isUniqueViolation(err error) bool {
	return strings.Contains(err.Error(), "23505")
}
