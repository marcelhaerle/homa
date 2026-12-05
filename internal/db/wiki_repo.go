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

// WikiPathRedirect represents a redirect from a historical Path to a Wiki Page ID.
type WikiPathRedirect struct {
	OldPath string
	PageID  string
}

// WikiRedirectChanges describes redirects to upsert and Paths whose redirects should be cleared.
type WikiRedirectChanges struct {
	Add   []WikiPathRedirect
	Clear []string
}

// WikiMentionRecord represents a single indexed Mention from a Wiki Page to a target.
type WikiMentionRecord struct {
	SourcePageID string
	TargetType   string
	TargetID     string
	Label        string
}

// WikiSearchHitRecord represents a ranked FTS5 search hit over Wiki Page title and body.
type WikiSearchHitRecord struct {
	PageID  string
	Title   string
	Snippet string
}

// WikiPageEntityType is the polymorphic entity_tags.entity_type key for Wiki Pages.
const WikiPageEntityType = "wiki_page"

// ErrEditConflict indicates an optimistic-concurrency precondition failed because
// the target Wiki Page was modified after the caller loaded it.
var ErrEditConflict = errors.New("wiki page edit conflict")

// WikiRepository abstracts persistence for Wiki Pages, Path redirects, Mentions, and Tags.
type WikiRepository interface {
	CreateWikiPage(ctx context.Context, page WikiPageRecord, clearRedirectPath string, mentions []WikiMentionRecord, tagIDs []string) (WikiPageRecord, error)
	GetWikiPageByID(ctx context.Context, id string) (WikiPageRecord, error)
	ListAllWikiPages(ctx context.Context) ([]WikiPageRecord, error)
	ListRecentWikiPages(ctx context.Context, limit int) ([]WikiPageRecord, error)
	UpdateWikiPage(ctx context.Context, page WikiPageRecord, expectedUpdatedAt *time.Time, redirects WikiRedirectChanges, mentions []WikiMentionRecord, tagIDs *[]string) (WikiPageRecord, error)
	DeleteWikiPageReparentingChildren(ctx context.Context, id string, redirects WikiRedirectChanges) (bool, []WikiSlugCollision, error)
	GetWikiPathRedirect(ctx context.Context, oldPath string) (string, error)
	ListWikiBacklinkPageIDs(ctx context.Context, targetType, targetID string) ([]string, error)
	SearchWikiPages(ctx context.Context, matchExpr string, limit int) ([]WikiSearchHitRecord, error)
	ListTags(ctx context.Context) ([]TagRecord, error)
	ListTagsForWikiPage(ctx context.Context, pageID string) ([]TagRecord, error)
	ListWikiPageTagsByPageID(ctx context.Context) (map[string][]TagRecord, error)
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

// CreateWikiPage inserts a new Wiki Page, removes any redirect occupying its Path,
// indexes its Mentions, assigns any shared Tags, and returns the created Page with joined editor info.
func (r *SQLiteWikiRepository) CreateWikiPage(
	ctx context.Context,
	page WikiPageRecord,
	clearRedirectPath string,
	mentions []WikiMentionRecord,
	tagIDs []string,
) (WikiPageRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return WikiPageRecord{}, fmt.Errorf("begin create wiki page tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	_, err = qtx.CreateWikiPage(ctx, sqlc.CreateWikiPageParams{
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

	if clearRedirectPath != "" {
		if err := qtx.DeleteWikiPathRedirect(ctx, clearRedirectPath); err != nil {
			return WikiPageRecord{}, fmt.Errorf("clear wiki path redirect on create: %w", err)
		}
	}

	if err := replaceWikiMentions(ctx, qtx, page.ID, mentions); err != nil {
		return WikiPageRecord{}, err
	}

	if err := insertEntityTags(ctx, qtx, WikiPageEntityType, page.ID, tagIDs); err != nil {
		return WikiPageRecord{}, err
	}

	if err := tx.Commit(); err != nil {
		return WikiPageRecord{}, fmt.Errorf("commit create wiki page tx: %w", err)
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

// UpdateWikiPage updates an existing Wiki Page, atomically enforces expectedUpdatedAt
// when provided, records any old-Path redirects and clears redirects for newly occupied Paths,
// rewrites the Page's Mention index entries and (when tagIDs != nil) its shared Tag assignments,
// and returns the updated Page with joined editor info.
func (r *SQLiteWikiRepository) UpdateWikiPage(
	ctx context.Context,
	page WikiPageRecord,
	expectedUpdatedAt *time.Time,
	redirects WikiRedirectChanges,
	mentions []WikiMentionRecord,
	tagIDs *[]string,
) (WikiPageRecord, error) {
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return WikiPageRecord{}, fmt.Errorf("begin update wiki page tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.queries.WithTx(tx)
	nowStr := page.UpdatedAt.UTC().Format(time.RFC3339Nano)
	if expectedUpdatedAt != nil {
		_, err = qtx.UpdateWikiPageIfUpdatedAt(ctx, sqlc.UpdateWikiPageIfUpdatedAtParams{
			Title:             page.Title,
			Slug:              page.Slug,
			Body:              page.Body,
			ParentPageID:      nullableStringPtr(page.ParentPageID),
			LastEditedBy:      nullableStringPtr(page.LastEditedBy),
			UpdatedAt:         nowStr,
			ID:                page.ID,
			ExpectedUpdatedAt: expectedUpdatedAt.UTC().Format(time.RFC3339Nano),
		})
		if errors.Is(err, sql.ErrNoRows) {
			if _, getErr := qtx.GetWikiPageByID(ctx, page.ID); getErr != nil {
				if errors.Is(getErr, sql.ErrNoRows) {
					return WikiPageRecord{}, sql.ErrNoRows
				}
				return WikiPageRecord{}, fmt.Errorf("verify wiki page existence after conflict: %w", getErr)
			}
			return WikiPageRecord{}, ErrEditConflict
		}
	} else {
		_, err = qtx.UpdateWikiPage(ctx, sqlc.UpdateWikiPageParams{
			Title:        page.Title,
			Slug:         page.Slug,
			Body:         page.Body,
			ParentPageID: nullableStringPtr(page.ParentPageID),
			LastEditedBy: nullableStringPtr(page.LastEditedBy),
			UpdatedAt:    nowStr,
			ID:           page.ID,
		})
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WikiPageRecord{}, sql.ErrNoRows
		}
		if isUniqueConstraintErr(err) {
			return WikiPageRecord{}, ErrConflict
		}
		return WikiPageRecord{}, fmt.Errorf("update wiki page: %w", err)
	}

	if err := applyWikiRedirectChanges(ctx, qtx, redirects, nowStr); err != nil {
		return WikiPageRecord{}, err
	}

	if err := replaceWikiMentions(ctx, qtx, page.ID, mentions); err != nil {
		return WikiPageRecord{}, err
	}

	if tagIDs != nil {
		if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
			EntityType: WikiPageEntityType,
			EntityID:   page.ID,
		}); err != nil {
			return WikiPageRecord{}, fmt.Errorf("clear wiki page tags: %w", err)
		}
		if err := insertEntityTags(ctx, qtx, WikiPageEntityType, page.ID, *tagIDs); err != nil {
			return WikiPageRecord{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return WikiPageRecord{}, fmt.Errorf("commit update wiki page tx: %w", err)
	}
	return r.GetWikiPageByID(ctx, page.ID)
}

// DeleteWikiPageReparentingChildren deletes a Wiki Page and re-parents its direct children
// to the deleted Page's parent (or root) in a single transaction. If any re-parented child's
// slug would collide with an existing sibling at the target parent, the transaction is rolled
// back and the collisions are returned.
func (r *SQLiteWikiRepository) DeleteWikiPageReparentingChildren(
	ctx context.Context,
	id string,
	redirects WikiRedirectChanges,
) (bool, []WikiSlugCollision, error) {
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

	if err := qtx.DeleteEntityTags(ctx, sqlc.DeleteEntityTagsParams{
		EntityType: WikiPageEntityType,
		EntityID:   id,
	}); err != nil {
		return false, nil, fmt.Errorf("delete wiki page entity tags: %w", err)
	}

	// Delete the page first to free its own slug at target.ParentPageID (in case a child
	// has the same slug as the deleted page). The FK on wiki_pages.parent_page_id is
	// DEFERRABLE INITIALLY DEFERRED so children can be re-parented immediately afterwards
	// before COMMIT, while wiki_path_redirects.page_id ON DELETE CASCADE cleans up all
	// redirects pointing to the deleted page.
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

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	if err := applyWikiRedirectChanges(ctx, qtx, redirects, nowStr); err != nil {
		return false, nil, err
	}

	if err := tx.Commit(); err != nil {
		return false, nil, fmt.Errorf("commit delete wiki page tx: %w", err)
	}
	return true, nil, nil
}

// GetWikiPathRedirect resolves a historical Path to its target Wiki Page ID.
func (r *SQLiteWikiRepository) GetWikiPathRedirect(ctx context.Context, oldPath string) (string, error) {
	pageID, err := r.queries.GetWikiPathRedirect(ctx, oldPath)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", sql.ErrNoRows
		}
		return "", fmt.Errorf("get wiki path redirect: %w", err)
	}
	return pageID, nil
}

// ListWikiBacklinkPageIDs returns the distinct source Wiki Page IDs that mention targetType/targetID.
func (r *SQLiteWikiRepository) ListWikiBacklinkPageIDs(ctx context.Context, targetType, targetID string) ([]string, error) {
	ids, err := r.queries.ListWikiBacklinkPageIDs(ctx, sqlc.ListWikiBacklinkPageIDsParams{
		TargetType: targetType,
		TargetID:   targetID,
	})
	if err != nil {
		return nil, fmt.Errorf("list wiki backlink page ids: %w", err)
	}
	return ids, nil
}

// SearchWikiPages executes a hand-written SQLite FTS5 search query over Wiki Page titles and bodies.
// Title matches are weighted above body matches via bm25(wiki_pages_fts, 10.0, 1.0).
// Hand-written SQL is used here because sqlc cannot parse FTS5 MATCH/snippet/bm25 queries.
func (r *SQLiteWikiRepository) SearchWikiPages(ctx context.Context, matchExpr string, limit int) ([]WikiSearchHitRecord, error) {
	if matchExpr == "" || limit <= 0 {
		return []WikiSearchHitRecord{}, nil
	}
	const query = `
SELECT
	p.id,
	p.title,
	snippet(wiki_pages_fts, -1, '<mark>', '</mark>', '…', 24) AS snippet
FROM wiki_pages_fts
JOIN wiki_pages p ON p.rowid = wiki_pages_fts.rowid
WHERE wiki_pages_fts MATCH ?
ORDER BY bm25(wiki_pages_fts, 10.0, 1.0) ASC, p.updated_at DESC, p.id ASC
LIMIT ?`

	rows, err := r.conn.QueryContext(ctx, query, matchExpr, limit)
	if err != nil {
		return nil, fmt.Errorf("search wiki pages fts: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	hits := make([]WikiSearchHitRecord, 0)
	for rows.Next() {
		var hit WikiSearchHitRecord
		if err := rows.Scan(&hit.PageID, &hit.Title, &hit.Snippet); err != nil {
			return nil, fmt.Errorf("scan wiki search hit: %w", err)
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate wiki search hits: %w", err)
	}
	return hits, nil
}

// ListTags returns all shared tags ordered by name.
func (r *SQLiteWikiRepository) ListTags(ctx context.Context) ([]TagRecord, error) {
	rows, err := r.queries.ListTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	return mapTagRows(rows)
}

// ListTagsForWikiPage returns all shared tags assigned to a specific Wiki Page.
func (r *SQLiteWikiRepository) ListTagsForWikiPage(ctx context.Context, pageID string) ([]TagRecord, error) {
	rows, err := r.queries.ListTagsForEntity(ctx, sqlc.ListTagsForEntityParams{
		EntityType: WikiPageEntityType,
		EntityID:   pageID,
	})
	if err != nil {
		return nil, fmt.Errorf("list wiki page tags: %w", err)
	}
	return mapTagRows(rows)
}

// ListWikiPageTagsByPageID loads all shared tag assignments for Wiki Pages keyed by Page ID.
func (r *SQLiteWikiRepository) ListWikiPageTagsByPageID(ctx context.Context) (map[string][]TagRecord, error) {
	rows, err := r.queries.ListAllEntityTagsByType(ctx, WikiPageEntityType)
	if err != nil {
		return nil, fmt.Errorf("list all wiki page tags: %w", err)
	}
	grouped := make(map[string][]TagRecord)
	for _, row := range rows {
		rec, mapErr := mapTagRow(sqlc.Tag{
			ID:        row.ID,
			Name:      row.Name,
			Slug:      row.Slug,
			Color:     row.Color,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
		})
		if mapErr != nil {
			return nil, mapErr
		}
		grouped[row.EntityID] = append(grouped[row.EntityID], rec)
	}
	return grouped, nil
}

func replaceWikiMentions(
	ctx context.Context,
	qtx *sqlc.Queries,
	sourcePageID string,
	mentions []WikiMentionRecord,
) error {
	if err := qtx.DeleteWikiMentionsBySourcePage(ctx, sourcePageID); err != nil {
		return fmt.Errorf("clear wiki mentions for page %q: %w", sourcePageID, err)
	}
	for _, m := range mentions {
		if m.TargetType == "" || m.TargetID == "" {
			continue
		}
		if err := qtx.UpsertWikiMention(ctx, sqlc.UpsertWikiMentionParams{
			SourcePageID: sourcePageID,
			TargetType:   m.TargetType,
			TargetID:     m.TargetID,
			Label:        m.Label,
		}); err != nil {
			return fmt.Errorf("upsert wiki mention (%s:%s): %w", m.TargetType, m.TargetID, err)
		}
	}
	return nil
}

func applyWikiRedirectChanges(
	ctx context.Context,
	qtx *sqlc.Queries,
	redirects WikiRedirectChanges,
	nowStr string,
) error {
	for _, redir := range redirects.Add {
		if redir.OldPath == "" || redir.PageID == "" {
			continue
		}
		if err := qtx.UpsertWikiPathRedirect(ctx, sqlc.UpsertWikiPathRedirectParams{
			OldPath:   redir.OldPath,
			PageID:    redir.PageID,
			CreatedAt: nowStr,
		}); err != nil {
			return fmt.Errorf("upsert wiki path redirect %q: %w", redir.OldPath, err)
		}
	}
	for _, path := range redirects.Clear {
		if path == "" {
			continue
		}
		if err := qtx.DeleteWikiPathRedirect(ctx, path); err != nil {
			return fmt.Errorf("delete wiki path redirect %q: %w", path, err)
		}
	}
	return nil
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
