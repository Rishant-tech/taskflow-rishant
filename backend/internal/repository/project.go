package repository

import (
	"context"
	"errors"
	"fmt"

	"taskflow/internal/model"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ProjectRepo struct {
	pool *pgxpool.Pool
}

func NewProjectRepo(pool *pgxpool.Pool) *ProjectRepo {
	return &ProjectRepo{pool: pool}
}

func (r *ProjectRepo) List(ctx context.Context, userID uuid.UUID) ([]*model.Project, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT p.id, p.name, p.description, p.owner_id, p.created_at
		 FROM projects p
		 LEFT JOIN tasks t ON t.project_id = p.id
		 WHERE p.owner_id = $1 OR t.assignee_id = $1
		 ORDER BY p.created_at DESC`,
		[16]byte(userID),
	)
	if err != nil {
		return nil, fmt.Errorf("ProjectRepo.List: %w", err)
	}
	defer rows.Close()

	var projects []*model.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	if projects == nil {
		projects = []*model.Project{}
	}
	return projects, rows.Err()
}

func (r *ProjectRepo) Create(ctx context.Context, name, description string, ownerID uuid.UUID) (*model.Project, error) {
	p := &model.Project{}
	var rawID [16]byte
	var rawOwnerID [16]byte

	err := r.pool.QueryRow(ctx,
		`INSERT INTO projects (name, description, owner_id)
		 VALUES ($1, $2, $3)
		 RETURNING id, name, description, owner_id, created_at`,
		name, description, [16]byte(ownerID),
	).Scan(&rawID, &p.Name, &p.Description, &rawOwnerID, &p.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("ProjectRepo.Create: %w", err)
	}
	p.ID = uuid.UUID(rawID)
	p.OwnerID = uuid.UUID(rawOwnerID)
	return p, nil
}

func (r *ProjectRepo) GetByID(ctx context.Context, id uuid.UUID) (*model.Project, error) {
	p := &model.Project{}
	var rawID, rawOwnerID [16]byte

	err := r.pool.QueryRow(ctx,
		`SELECT id, name, description, owner_id, created_at FROM projects WHERE id = $1`,
		[16]byte(id),
	).Scan(&rawID, &p.Name, &p.Description, &rawOwnerID, &p.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("ProjectRepo.GetByID: %w", err)
	}
	p.ID = uuid.UUID(rawID)
	p.OwnerID = uuid.UUID(rawOwnerID)
	return p, nil
}

func (r *ProjectRepo) Update(ctx context.Context, id uuid.UUID, name, description *string) (*model.Project, error) {
	p := &model.Project{}
	var rawID, rawOwnerID [16]byte

	err := r.pool.QueryRow(ctx,
		`UPDATE projects
		 SET name        = COALESCE($2, name),
		     description = COALESCE($3, description)
		 WHERE id = $1
		 RETURNING id, name, description, owner_id, created_at`,
		[16]byte(id), name, description,
	).Scan(&rawID, &p.Name, &p.Description, &rawOwnerID, &p.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("ProjectRepo.Update: %w", err)
	}
	p.ID = uuid.UUID(rawID)
	p.OwnerID = uuid.UUID(rawOwnerID)
	return p, nil
}

func (r *ProjectRepo) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM projects WHERE id = $1`, [16]byte(id),
	)
	if err != nil {
		return fmt.Errorf("ProjectRepo.Delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ProjectRepo) IsAccessible(ctx context.Context, projectID, userID uuid.UUID) (bool, error) {
	var accessible bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM projects p
			LEFT JOIN tasks t ON t.project_id = p.id
			WHERE p.id = $1 AND (p.owner_id = $2 OR t.assignee_id = $2)
		)`,
		[16]byte(projectID), [16]byte(userID),
	).Scan(&accessible)
	return accessible, err
}

func scanProject(rows pgx.Rows) (*model.Project, error) {
	p := &model.Project{}
	var rawID, rawOwnerID [16]byte
	if err := rows.Scan(&rawID, &p.Name, &p.Description, &rawOwnerID, &p.CreatedAt); err != nil {
		return nil, fmt.Errorf("scanProject: %w", err)
	}
	p.ID = uuid.UUID(rawID)
	p.OwnerID = uuid.UUID(rawOwnerID)
	return p, nil
}
