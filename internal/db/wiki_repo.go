package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"homa/internal/db/sqlc"
)

// WikiPageRecord represents a persisted Wiki Page with optional editor metadata.
type WikiPageRecord struct {
	ID                string
	Title             string
	Slug              string
	Body              string
	ParentPageID      *string
	LastEditedBy      *string
	LastEditedByName  string
	LastEditedByEmail string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// WikiSlugCollision describes a child Page whose slug would collide with an existing
// sibling if its parent Page were deleted and the child were moved up.
type WikiSlugCollision struct {
	ChildID              string
	ChildTitle           string
	Slug                 string
	ConflictingPageID    string
	ConflictingPageTitle string
}

// WikiRepository abstracts persistence for Wiki Pages.
type WikiRepository interface {
	CreateWikiPage(ctx context.Context, page WikiPageRecord) (WikiPageRecord, error)
	GetWikiPageByID(ctx context.Context, id string) (WikiPageRecord, error)
	ListAllWikiPages(ctx context.Context) ([]WikiPageRecord, error)
	ListRecentWikiPages(ctx context.Context, limit int) ([]WikiPageRecord, error)
	UpdateWikiPage(ctx context.Context, page WikiPageRecord) (WikiPageRecord, error)
	DeleteWikiPageReparentingChildren(ctx context.Context, id string) (bool, []WikiSlugCollision, error)
}

// SQLiteWikiRepository implements WikiRepository against SQLite via sqlc.
type SQLiteWikiRepository struct {
	conn    *sql.DB
	queries *sqlc.Queries
}

// NewSQLiteWikiRepository constructs a SQLite-backed WikiRepository.
func NewSQLiteWikiRepository(conn *sql.DB) *SQLiteWikiRepository {
	return &SQLiteWikiRepository{
		conn:    conn,
		queries: sqlc.New(conn),
	}
}

// CreateWikiPage inserts a new Wiki Page and returns it with joined editor info.
func (r *SQLiteWikiRepository) CreateWikiPage(ctx context.Context, page WikiPageRecord) (WikiPageRecord, error) {
	_, err := r.queries.CreateWikiPage(ctx, sqlc.CreateWikiPageParams{
		ID:           page.ID,
		Title:        page.Title,
		Slug:         page.Slug,
		Body:         page.Body,
		ParentPageID: nullableStringPtr(page.ParentPageID),
		LastEditedBy: nullableStringPtr(page.LastEditedBy),
		CreatedAt:    page.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:    page.UpdatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		if isUniqueConstraintErr(err) {
			return WikiPageRecord{}, ErrConflict
		}
		return WikiPageRecord{}, fmt.Errorf("insert wiki page: %w", err)
	}
	return r.GetWikiPageByID(ctx, page.ID)
}

// GetWikiPageByID returns a single Wiki Page by ID.
func (r *SQLiteWikiRepository) GetWikiPageByID(ctx context.Context, id string) (WikiPageRecord, error) {
	row, err := r.queries.GetWikiPageByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WikiPageRecord{}, sql.ErrNoRows
		}
		return WikiPageRecord{}, fmt.Errorf("get wiki page by id: %w", err)
	}
	return mapWikiPageRow(
		row.ID,
		row.Title,
		row.Slug,
		row.Body,
		row.ParentPageID,
		row.LastEditedBy,
		row.LastEditedByName,
		row.LastEditedByEmail,
		row.CreatedAt,
		row.UpdatedAt,
	)
}

// ListAllWikiPages returns every Wiki Page ordered alphabetically by title.
func (r *SQLiteWikiRepository) ListAllWikiPages(ctx context.Context) ([]WikiPageRecord, error) {
	rows, err := r.queries.ListAllWikiPages(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all wiki pages: %w", err)
	}
	out := make([]WikiPageRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapWikiPageRow(
			row.ID,
			row.Title,
			row.Slug,
			row.Body,
			row.ParentPageID,
			row.LastEditedBy,
			row.LastEditedByName,
			row.LastEditedByEmail,
			row.CreatedAt,
			row.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// ListRecentWikiPages returns the most recently updated Wiki Pages up to limit.
func (r *SQLiteWikiRepository) ListRecentWikiPages(ctx context.Context, limit int) ([]WikiPageRecord, error) {
	rows, err := r.queries.ListRecentWikiPages(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("list recent wiki pages: %w", err)
	}
	out := make([]WikiPageRecord, 0, len(rows))
	for _, row := range rows {
		rec, err := mapWikiPageRow(
			row.ID,
			row.Title,
			row.Slug,
			row.Body,
			row.ParentPageID,
			row.LastEditedBy,
			row.LastEditedByName,
			row.LastEditedByEmail,
			row.CreatedAt,
			row.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

// UpdateWikiPage updates an existing Wiki Page and returns it with joined editor info.
func (r *SQLiteWikiRepository) UpdateWikiPage(ctx context.Context, page WikiPageRecord) (WikiPageRecord, error) {
	_, err := r.queries.UpdateWikiPage(ctx, sqlc.UpdateWikiPageParams{
		Title:        page.Title,
		Slug:         page.Slug,
		Body:         page.Body,
		ParentPageID: nullableStringPtr(page.ParentPageID),
		LastEditedBy: nullableStringPtr(page.LastEditedBy),
		UpdatedAt:    page.UpdatedAt.UTC().Format(time.RFC3339Nano),
		ID:           page.ID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WikiPageRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return WikiPageRecord{}, ErrConflict
		}
		return WikiPageRecord{}, fmt.Errorf("update wiki page: %w", err)
	}
	return r.GetWikiPageByID(ctx, page.ID)
}

// DeleteWikiPageReparentingChildren deletes a Wiki Page and re-parents its direct children
// to the deleted Page's parent (or root) in a single transaction. If any re-parented child's
// slug would collide with an existing sibling at the target parent, the transaction is rolled
// back and the collisions are returned.
func (r *SQLiteWikiRepository) DeleteWikiPageReparentingChildren(ctx context.Context, id string) (bool, []WikiSlugCollision, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, nil, fmt.Errorf("begin delete wiki page tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)

	target, err := qtx.GetWikiPageByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil, nil
		}
		return false, nil, fmt.Errorf("load wiki page for delete: %w", err)
	}

	children, err := qtx.ListWikiPagesByParent(ctx, sql.NullString{String: id, Valid: true})
	if err != nil {
		return false, nil, fmt.Errorf("list child wiki pages for delete: %w", err)
	}

	if len(children) > 0 {
		var targetSiblings []sqlc.WikiPage
		if target.ParentPageID.Valid && target.ParentPageID.String != "" {
			targetSiblings, err = qtx.ListWikiPagesByParent(ctx, target.ParentPageID)
		} else {
			targetSiblings, err = qtx.ListRootWikiPages(ctx)
		}
		if err != nil {
			return false, nil, fmt.Errorf("list target siblings for delete: %w", err)
		}

		siblingBySlug := make(map[string]sqlc.WikiPage, len(targetSiblings))
		for _, sib := range targetSiblings {
			if sib.ID == id {
				continue
			}
			siblingBySlug[sib.Slug] = sib
		}

		var collisions []WikiSlugCollision
		for _, child := range children {
			if existing, ok := siblingBySlug[child.Slug]; ok {
				collisions = append(collisions, WikiSlugCollision{
					ChildID:              child.ID,
					ChildTitle:           child.Title,
					Slug:                 child.Slug,
					ConflictingPageID:    existing.ID,
					ConflictingPageTitle: existing.Title,
				})
			}
		}
		if len(collisions) > 0 {
			return false, collisions, nil
		}
	}

	// Delete the page first to free its own slug at target.ParentPageID (in case a child
	// has the same slug as the deleted page). The FK is DEFERRABLE INITIALLY DEFERRED so
	// children can be re-parented immediately afterwards before COMMIT.
	affected, err := qtx.DeleteWikiPage(ctx, id)
	if err != nil {
		return false, nil, fmt.Errorf("delete wiki page: %w", err)
	}
	if affected == 0 {
		return false, nil, nil
	}

	if len(children) > 0 {
		if err := qtx.ReparentWikiPages(ctx, sqlc.ReparentWikiPagesParams{
			ParentPageID:   target.ParentPageID,
			ParentPageID_2: sql.NullString{String: id, Valid: true},
		}); err != nil {
			return false, nil, fmt.Errorf("reparent child wiki pages: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, nil, fmt.Errorf("commit delete wiki page tx: %w", err)
	}
	return true, nil, nil
}

func mapWikiPageRow(
	id, title, slug, body string,
	parentPageID, lastEditedBy, lastEditedByName, lastEditedByEmail sql.NullString,
	createdAtStr, updatedAtStr string,
) (WikiPageRecord, error) {
	createdAt, err := parseTimestamp(createdAtStr)
	if err != nil {
		return WikiPageRecord{}, fmt.Errorf("parse wiki page created_at: %w", err)
	}
	updatedAt, err := parseTimestamp(updatedAtStr)
	if err != nil {
		return WikiPageRecord{}, fmt.Errorf("parse wiki page updated_at: %w", err)
	}
	var parentPtr *string
	if parentPageID.Valid && parentPageID.String != "" {
		v := parentPageID.String
		parentPtr = &v
	}
	var editorPtr *string
	if lastEditedBy.Valid && lastEditedBy.String != "" {
		v := lastEditedBy.String
		editorPtr = &v
	}
	return WikiPageRecord{
		ID:                id,
		Title:             title,
		Slug:              slug,
		Body:              body,
		ParentPageID:      parentPtr,
		LastEditedBy:      editorPtr,
		LastEditedByName:  lastEditedByName.String,
		LastEditedByEmail: lastEditedByEmail.String,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}, nil
}
