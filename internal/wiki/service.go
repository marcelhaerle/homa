package wiki

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"homa/internal/db"
)

var (
	// ErrValidation indicates invalid user input (bad slug, reserved "-", cyclic move, etc.).
	ErrValidation = errors.New("validation failed")
	// ErrNotFound indicates a Wiki Page was not found.
	ErrNotFound = errors.New("wiki page not found")
	// ErrConflict indicates a sibling slug uniqueness violation.
	ErrConflict = errors.New("wiki page slug already exists among siblings")
	// ErrDeleteCollision indicates deleting a Page would cause re-parented children to collide with existing siblings.
	ErrDeleteCollision = errors.New("cannot delete page due to sibling slug collisions")
)

// EditConflictError indicates that a Page update or move failed its optimistic-concurrency
// precondition because the Page changed after the caller loaded it.
type EditConflictError struct {
	CurrentPage Page
}

func (e *EditConflictError) Error() string {
	return "wiki page was modified since you loaded it"
}

const (
	maxTitleLength = 200
	maxSlugLength  = 120
	reservedSlug   = "-"
)

// PageEditor identifies the user who last edited a Wiki Page.
type PageEditor struct {
	ID          string `json:"id" doc:"User ID"`
	DisplayName string `json:"display_name" doc:"User display name"`
	Email       string `json:"email" doc:"User email address"`
}

// PageBreadcrumb represents a single ancestor (or the Page itself) in a Page's Path.
type PageBreadcrumb struct {
	ID    string `json:"id" doc:"Page ID"`
	Title string `json:"title" doc:"Page title"`
	Slug  string `json:"slug" doc:"Page slug segment"`
	Path  string `json:"path" doc:"Full slash-delimited Path to this Page"`
}

// PageTag represents a shared Tag assigned to a Wiki Page.
type PageTag struct {
	ID    string `json:"id" doc:"Unique tag identifier"`
	Name  string `json:"name" doc:"Human-readable tag label"`
	Slug  string `json:"slug" doc:"Normalized unique tag slug"`
	Color string `json:"color" doc:"Hex color (#RRGGBB) for visual grouping"`
}

// Page is the full representation of a Wiki Page.
type Page struct {
	ID           string            `json:"id" doc:"Unique Page identifier"`
	Title        string            `json:"title" doc:"Page title"`
	Slug         string            `json:"slug" doc:"URL slug unique among siblings"`
	Path         string            `json:"path" doc:"Full slash-delimited Path from root to this Page"`
	Body         string            `json:"body" doc:"Markdown body content"`
	ParentPageID *string           `json:"parent_page_id,omitempty" doc:"Optional parent Page ID"`
	Breadcrumbs  []PageBreadcrumb  `json:"breadcrumbs" doc:"Ordered ancestor chain ending with this Page"`
	ChildCount   int               `json:"child_count" doc:"Number of direct child Pages"`
	Tags         []PageTag         `json:"tags" doc:"Shared tags assigned to this Page"`
	Mentions     []ResolvedMention `json:"mentions" doc:"Resolved targets for Mentions present in the Page body"`
	LastEditedBy *PageEditor       `json:"last_edited_by,omitempty" doc:"User who last edited this Page"`
	CreatedAt    time.Time         `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt    time.Time         `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// PageSummary is a lightweight Page item used for recently updated lists.
type PageSummary struct {
	ID           string      `json:"id" doc:"Unique Page identifier"`
	Title        string      `json:"title" doc:"Page title"`
	Slug         string      `json:"slug" doc:"URL slug"`
	Path         string      `json:"path" doc:"Full slash-delimited Path"`
	ParentPageID *string     `json:"parent_page_id,omitempty" doc:"Optional parent Page ID"`
	Tags         []PageTag   `json:"tags" doc:"Shared tags assigned to this Page"`
	LastEditedBy *PageEditor `json:"last_edited_by,omitempty" doc:"User who last edited this Page"`
	UpdatedAt    time.Time   `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// PageTreeItem is a recursive node in the Wiki Page tree.
type PageTreeItem struct {
	ID           string         `json:"id" doc:"Unique Page identifier"`
	Title        string         `json:"title" doc:"Page title"`
	Slug         string         `json:"slug" doc:"URL slug"`
	Path         string         `json:"path" doc:"Full slash-delimited Path"`
	ParentPageID *string        `json:"parent_page_id,omitempty" doc:"Optional parent Page ID"`
	Tags         []PageTag      `json:"tags" doc:"Shared tags assigned to this Page"`
	ChildCount   int            `json:"child_count" doc:"Number of direct child Pages"`
	Children     []PageTreeItem `json:"children" doc:"Direct child Pages sorted alphabetically by title"`
}

// SearchHit represents a ranked full-text search match over Wiki Pages.
type SearchHit struct {
	ID      string `json:"id" doc:"Unique Page identifier"`
	Title   string `json:"title" doc:"Page title"`
	Path    string `json:"path" doc:"Full slash-delimited Path from root to this Page"`
	Snippet string `json:"snippet" doc:"Highlighted search snippet with <mark> tags around matched terms"`
}

// CreatePageInput contains fields for creating a new Wiki Page.
type CreatePageInput struct {
	Title        string
	Slug         string
	Body         string
	ParentPageID *string
	TagIDs       []string
	EditorUserID string
}

// UpdatePageInput contains partial fields for updating a Wiki Page.
type UpdatePageInput struct {
	Title             *string
	Slug              *string
	Body              *string
	ParentPageID      *string    // nil = unchanged, "" = move to root, non-empty = move to parent
	TagIDs            *[]string  // nil = unchanged, non-nil = complete replacement list of tag IDs
	ExpectedUpdatedAt *time.Time // optional optimistic-concurrency precondition
	EditorUserID      string
}

// Option configures a Wiki Service.
type Option func(*Service)

// WithMentionables registers additional mentionable types with the Wiki Service's registry.
func WithMentionables(specs ...MentionableType) Option {
	return func(s *Service) {
		for _, spec := range specs {
			s.mentions.Register(spec)
		}
	}
}

// Service implements Wiki Page business logic.
type Service struct {
	repo     db.WikiRepository
	mentions *MentionRegistry
}

// NewService constructs a Wiki Service backed by repo.
func NewService(repo db.WikiRepository, opts ...Option) *Service {
	registry := NewMentionRegistry()
	registry.Register(newPageMentionable(repo))
	svc := &Service{
		repo:     repo,
		mentions: registry,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// AutocompleteMentions searches across all registered mentionable types.
func (s *Service) AutocompleteMentions(ctx context.Context, query string, limit int) ([]MentionSearchResult, error) {
	return s.mentions.Search(ctx, query, limit)
}

// SearchPages performs full-text prefix search over Wiki Page titles and bodies,
// ranking title matches above body matches and returning resolved Paths and snippets.
func (s *Service) SearchPages(ctx context.Context, rawQuery string, limit int) ([]SearchHit, error) {
	matchExpr := buildFTSMatchQuery(rawQuery)
	if matchExpr == "" {
		return []SearchHit{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	rawHits, err := s.repo.SearchWikiPages(ctx, matchExpr, limit)
	if err != nil {
		return nil, err
	}
	if len(rawHits) == 0 {
		return []SearchHit{}, nil
	}

	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildPageIndex(all)

	out := make([]SearchHit, 0, len(rawHits))
	for _, h := range rawHits {
		path := idx.pathOf(h.PageID)
		if path == "" {
			continue
		}
		out = append(out, SearchHit{
			ID:      h.PageID,
			Title:   h.Title,
			Path:    path,
			Snippet: h.Snippet,
		})
	}
	return out, nil
}

// buildFTSMatchQuery converts arbitrary user input into a safe FTS5 prefix MATCH expression.
// Extracting alphanumeric tokens and wrapping each as "<token>"* prevents syntax errors from
// unbalanced quotes, bare boolean operators (AND/OR/NOT/NEAR), or column-filter colons.
func buildFTSMatchQuery(raw string) string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, `"`+cur.String()+`"*`)
			cur.Reset()
		}
	}
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return strings.Join(tokens, " ")
}

// MentionRegistry returns the service's configured mentionable registry.
func (s *Service) MentionRegistry() *MentionRegistry {
	return s.mentions
}

// ListPageBacklinks returns the Wiki Pages that mention the specified Page ID.
func (s *Service) ListPageBacklinks(ctx context.Context, pageID string) ([]PageSummary, error) {
	trimmed := strings.TrimSpace(pageID)
	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildPageIndex(all)
	if _, ok := idx.byID[trimmed]; !ok {
		return nil, ErrNotFound
	}
	return s.listBacklinksWithIndex(ctx, idx, MentionTypePage, trimmed)
}

// ListBacklinks returns the Wiki Pages that mention any registered mentionable target
// identified by targetType and targetID.
func (s *Service) ListBacklinks(ctx context.Context, targetType, targetID string) ([]PageSummary, error) {
	trimmedType := strings.TrimSpace(targetType)
	trimmedID := strings.TrimSpace(targetID)
	if trimmedType == "" || trimmedID == "" {
		return nil, fmt.Errorf("%w: target type and ID are required", ErrValidation)
	}
	spec, ok := s.mentions.Lookup(trimmedType)
	if !ok {
		return nil, fmt.Errorf("%w: unknown mentionable type %q", ErrValidation, trimmedType)
	}
	if spec.Resolve != nil {
		resolved, err := spec.Resolve(ctx, []string{trimmedID})
		if err != nil {
			return nil, fmt.Errorf("resolve %s %q: %w", trimmedType, trimmedID, err)
		}
		if _, exists := resolved[trimmedID]; !exists {
			return nil, ErrNotFound
		}
	}
	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildPageIndex(all)
	return s.listBacklinksWithIndex(ctx, idx, trimmedType, trimmedID)
}

func (s *Service) listBacklinksWithIndex(
	ctx context.Context,
	idx pageIndex,
	targetType string,
	targetID string,
) ([]PageSummary, error) {
	sourceIDs, err := s.repo.ListWikiBacklinkPageIDs(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}
	tagsByPage, err := s.repo.ListWikiPageTagsByPageID(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PageSummary, 0, len(sourceIDs))
	for _, srcID := range sourceIDs {
		rec, ok := idx.byID[srcID]
		if !ok {
			continue
		}
		out = append(out, PageSummary{
			ID:           rec.ID,
			Title:        rec.Title,
			Slug:         rec.Slug,
			Path:         idx.pathOf(rec.ID),
			ParentPageID: rec.ParentPageID,
			Tags:         toPageTags(tagsByPage[rec.ID]),
			LastEditedBy: toPageEditor(rec),
			UpdatedAt:    rec.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		li := strings.ToLower(out[i].Title)
		lj := strings.ToLower(out[j].Title)
		if li != lj {
			return li < lj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// CreatePage validates inputs, creates a new Page, and returns its hydrated view.
func (s *Service) CreatePage(ctx context.Context, input CreatePageInput) (Page, error) {
	title, err := validateTitle(input.Title)
	if err != nil {
		return Page{}, err
	}

	rawSlug := strings.TrimSpace(input.Slug)
	if rawSlug == "" {
		rawSlug = slugifyTitle(title)
	}
	slug, err := validateSlug(rawSlug)
	if err != nil {
		return Page{}, err
	}

	var parentID *string
	newPath := slug
	if input.ParentPageID != nil {
		trimmed := strings.TrimSpace(*input.ParentPageID)
		if trimmed != "" {
			all, err := s.repo.ListAllWikiPages(ctx)
			if err != nil {
				return Page{}, err
			}
			idx := buildPageIndex(all)
			if _, ok := idx.byID[trimmed]; !ok {
				return Page{}, fmt.Errorf("%w: parent page %q not found", ErrValidation, trimmed)
			}
			parentID = &trimmed
			newPath = idx.pathOf(trimmed) + "/" + slug
		}
	}

	var editorID *string
	if trimmed := strings.TrimSpace(input.EditorUserID); trimmed != "" {
		editorID = &trimmed
	}

	tagIDs, err := s.validateTagIDs(ctx, input.TagIDs)
	if err != nil {
		return Page{}, err
	}

	pageID := uuid.NewString()
	refreshedBody, mentionRecords, err := s.prepareMentionsForSave(ctx, pageID, input.Body)
	if err != nil {
		return Page{}, err
	}

	now := time.Now().UTC()
	rec := db.WikiPageRecord{
		ID:           pageID,
		Title:        title,
		Slug:         slug,
		Body:         refreshedBody,
		ParentPageID: parentID,
		LastEditedBy: editorID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	created, err := s.repo.CreateWikiPage(ctx, rec, newPath, mentionRecords, tagIDs)
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return Page{}, fmt.Errorf("%w: slug %q already exists among siblings", ErrConflict, slug)
		}
		return Page{}, err
	}

	return s.hydratePage(ctx, created.ID)
}

// GetPageByID returns a single Page with its Path, breadcrumbs, and child count.
func (s *Service) GetPageByID(ctx context.Context, id string) (Page, error) {
	return s.hydratePage(ctx, strings.TrimSpace(id))
}

// GetPageByPath resolves a slash-delimited Path (e.g. "network/vlans/iot") to a Page,
// falling back to recorded Path redirects when no live Page exists at the Path.
func (s *Service) GetPageByPath(ctx context.Context, rawPath string) (Page, error) {
	cleaned := strings.Trim(strings.TrimSpace(rawPath), "/")
	if cleaned == "" {
		return Page{}, fmt.Errorf("%w: path is required", ErrValidation)
	}
	rawSegments := strings.Split(cleaned, "/")
	segments := make([]string, 0, len(rawSegments))
	for _, seg := range rawSegments {
		seg = strings.ToLower(strings.TrimSpace(seg))
		if seg == "" {
			return Page{}, ErrNotFound
		}
		segments = append(segments, seg)
	}

	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return Page{}, err
	}
	idx := buildPageIndex(all)

	var currentParent string
	var matched *db.WikiPageRecord
	for _, seg := range segments {
		var found *db.WikiPageRecord
		for _, candidate := range idx.children[currentParent] {
			if candidate.Slug == seg {
				c := candidate
				found = &c
				break
			}
		}
		if found == nil {
			matched = nil
			break
		}
		matched = found
		currentParent = found.ID
	}
	if matched != nil {
		return s.attachPageDetails(ctx, idx.toPage(matched.ID))
	}

	// Fall back to recorded redirects.
	normalizedPath := strings.Join(segments, "/")
	targetID, err := s.repo.GetWikiPathRedirect(ctx, normalizedPath)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		return Page{}, err
	}
	if _, ok := idx.byID[targetID]; !ok {
		return Page{}, ErrNotFound
	}
	return s.attachPageDetails(ctx, idx.toPage(targetID))
}

// GetTree returns the Wiki Page hierarchy with siblings sorted alphabetically by title.
// When tagIDs is non-empty, only Pages matching all specified tags and their ancestors are returned.
func (s *Service) GetTree(ctx context.Context, rawTagIDs []string) ([]PageTreeItem, error) {
	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return nil, err
	}
	tagsByPage, err := s.repo.ListWikiPageTagsByPageID(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildPageIndex(all)
	filterTagIDs := normalizeFilterTagIDs(rawTagIDs)
	return idx.buildTree("", "", tagsByPage, filterTagIDs), nil
}

// ListRecent returns the most recently updated Pages with their computed Paths and Tags.
// When tagIDs is non-empty, only Pages matching all specified tags are returned.
func (s *Service) ListRecent(ctx context.Context, limit int, rawTagIDs []string) ([]PageSummary, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return nil, err
	}
	tagsByPage, err := s.repo.ListWikiPageTagsByPageID(ctx)
	if err != nil {
		return nil, err
	}
	idx := buildPageIndex(all)
	filterTagIDs := normalizeFilterTagIDs(rawTagIDs)

	var recent []db.WikiPageRecord
	if len(filterTagIDs) == 0 {
		recent, err = s.repo.ListRecentWikiPages(ctx, limit)
		if err != nil {
			return nil, err
		}
	} else {
		for _, rec := range all {
			if pageHasAllTags(tagsByPage[rec.ID], filterTagIDs) {
				recent = append(recent, rec)
			}
		}
		sort.Slice(recent, func(i, j int) bool {
			if !recent[i].UpdatedAt.Equal(recent[j].UpdatedAt) {
				return recent[i].UpdatedAt.After(recent[j].UpdatedAt)
			}
			return recent[i].ID < recent[j].ID
		})
		if len(recent) > limit {
			recent = recent[:limit]
		}
	}

	out := make([]PageSummary, 0, len(recent))
	for _, rec := range recent {
		out = append(out, PageSummary{
			ID:           rec.ID,
			Title:        rec.Title,
			Slug:         rec.Slug,
			Path:         idx.pathOf(rec.ID),
			ParentPageID: rec.ParentPageID,
			Tags:         toPageTags(tagsByPage[rec.ID]),
			LastEditedBy: toPageEditor(rec),
			UpdatedAt:    rec.UpdatedAt,
		})
	}
	return out, nil
}

// UpdatePage updates a Page's title, slug, body, and/or parent.
func (s *Service) UpdatePage(ctx context.Context, id string, input UpdatePageInput) (Page, error) {
	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return Page{}, err
	}
	idx := buildPageIndex(all)

	existing, ok := idx.byID[id]
	if !ok {
		return Page{}, ErrNotFound
	}
	if input.ExpectedUpdatedAt != nil && !existing.UpdatedAt.Equal(*input.ExpectedUpdatedAt) {
		current, attachErr := s.attachPageDetails(ctx, idx.toPage(existing.ID))
		if attachErr != nil {
			return Page{}, attachErr
		}
		return Page{}, &EditConflictError{CurrentPage: current}
	}

	title := existing.Title
	if input.Title != nil {
		validated, err := validateTitle(*input.Title)
		if err != nil {
			return Page{}, err
		}
		title = validated
	}

	slug := existing.Slug
	if input.Slug != nil {
		validated, err := validateSlug(*input.Slug)
		if err != nil {
			return Page{}, err
		}
		slug = validated
	}

	body := existing.Body
	if input.Body != nil {
		body = *input.Body
	}

	parentID := existing.ParentPageID
	if input.ParentPageID != nil {
		trimmed := strings.TrimSpace(*input.ParentPageID)
		if trimmed == "" {
			parentID = nil
		} else {
			if err := idx.validateMoveTarget(id, trimmed); err != nil {
				return Page{}, err
			}
			parentID = &trimmed
		}
	}

	editorID := existing.LastEditedBy
	if trimmed := strings.TrimSpace(input.EditorUserID); trimmed != "" {
		editorID = &trimmed
	}

	now := time.Now().UTC()
	if !now.After(existing.UpdatedAt) {
		now = existing.UpdatedAt.Add(time.Nanosecond)
	}

	var validatedTagIDs *[]string
	if input.TagIDs != nil {
		cleaned, tagErr := s.validateTagIDs(ctx, *input.TagIDs)
		if tagErr != nil {
			return Page{}, tagErr
		}
		validatedTagIDs = &cleaned
	}

	refreshedBody, mentionRecords, err := s.prepareMentionsForSave(ctx, existing.ID, body)
	if err != nil {
		return Page{}, err
	}

	updatedRec := db.WikiPageRecord{
		ID:           existing.ID,
		Title:        title,
		Slug:         slug,
		Body:         refreshedBody,
		ParentPageID: parentID,
		LastEditedBy: editorID,
		CreatedAt:    existing.CreatedAt,
		UpdatedAt:    now,
	}

	newPrefix := slug
	if parentID != nil {
		newPrefix = idx.pathOf(*parentID) + "/" + slug
	}
	redirects := idx.redirectChangesForSubtree(existing.ID, newPrefix)

	if _, err := s.repo.UpdateWikiPage(ctx, updatedRec, input.ExpectedUpdatedAt, redirects, mentionRecords, validatedTagIDs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Page{}, ErrNotFound
		}
		if errors.Is(err, db.ErrEditConflict) {
			current, hydrateErr := s.hydratePage(ctx, existing.ID)
			if hydrateErr != nil {
				return Page{}, hydrateErr
			}
			return Page{}, &EditConflictError{CurrentPage: current}
		}
		if errors.Is(err, db.ErrConflict) {
			return Page{}, fmt.Errorf("%w: slug %q already exists among siblings", ErrConflict, slug)
		}
		return Page{}, err
	}

	return s.hydratePage(ctx, existing.ID)
}

// MovePage moves a Page under a new parent Page (or to root when parentPageID is nil or empty).
func (s *Service) MovePage(
	ctx context.Context,
	id string,
	parentPageID *string,
	expectedUpdatedAt *time.Time,
	editorUserID string,
) (Page, error) {
	target := ""
	if parentPageID != nil {
		target = strings.TrimSpace(*parentPageID)
	}
	return s.UpdatePage(ctx, id, UpdatePageInput{
		ParentPageID:      &target,
		ExpectedUpdatedAt: expectedUpdatedAt,
		EditorUserID:      editorUserID,
	})
}

// DeletePage permanently deletes a Page and re-parents its direct children to its parent (or root).
func (s *Service) DeletePage(ctx context.Context, id string) error {
	trimmedID := strings.TrimSpace(id)

	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return err
	}
	idx := buildPageIndex(all)
	redirects := idx.redirectChangesForReparentedChildren(trimmedID)

	deleted, collisions, err := s.repo.DeleteWikiPageReparentingChildren(ctx, trimmedID, redirects)
	if err != nil {
		return err
	}
	if len(collisions) > 0 {
		parts := make([]string, 0, len(collisions))
		for _, c := range collisions {
			parts = append(parts, fmt.Sprintf("%q (child %q collides with %q)", c.Slug, c.ChildTitle, c.ConflictingPageTitle))
		}
		return fmt.Errorf("%w: moving children up would collide on slug(s): %s", ErrDeleteCollision, strings.Join(parts, ", "))
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}

func (s *Service) hydratePage(ctx context.Context, id string) (Page, error) {
	all, err := s.repo.ListAllWikiPages(ctx)
	if err != nil {
		return Page{}, err
	}
	idx := buildPageIndex(all)
	if _, ok := idx.byID[id]; !ok {
		return Page{}, ErrNotFound
	}
	return s.attachPageDetails(ctx, idx.toPage(id))
}

func (s *Service) prepareMentionsForSave(
	ctx context.Context,
	sourcePageID string,
	body string,
) (string, []db.WikiMentionRecord, error) {
	refs := ParseMentions(body)
	if len(refs) == 0 {
		return body, nil, nil
	}
	live, err := s.mentions.Resolve(ctx, refs)
	if err != nil {
		return "", nil, err
	}
	refreshedBody, records := RefreshMentionLabels(sourcePageID, body, live)
	return refreshedBody, records, nil
}

func (s *Service) attachPageDetails(ctx context.Context, page Page) (Page, error) {
	tagRecs, err := s.repo.ListTagsForWikiPage(ctx, page.ID)
	if err != nil {
		return Page{}, err
	}
	page.Tags = toPageTags(tagRecs)

	refs := ParseMentions(page.Body)
	if len(refs) == 0 {
		page.Mentions = []ResolvedMention{}
		return page, nil
	}
	live, err := s.mentions.Resolve(ctx, refs)
	if err != nil {
		return Page{}, err
	}
	page.Mentions = buildResolvedMentions(refs, live)
	return page, nil
}

func (s *Service) validateTagIDs(ctx context.Context, rawIDs []string) ([]string, error) {
	if len(rawIDs) == 0 {
		return []string{}, nil
	}
	allTags, err := s.repo.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(allTags))
	for _, t := range allTags {
		known[t.ID] = struct{}{}
	}

	seen := make(map[string]struct{}, len(rawIDs))
	cleaned := make([]string, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := known[id]; !ok {
			return nil, fmt.Errorf("%w: unknown tag id %q", ErrValidation, id)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	return cleaned, nil
}

func normalizeFilterTagIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			id := strings.TrimSpace(part)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

func pageHasAllTags(assigned []db.TagRecord, requiredIDs []string) bool {
	if len(requiredIDs) == 0 {
		return true
	}
	if len(assigned) < len(requiredIDs) {
		return false
	}
	have := make(map[string]struct{}, len(assigned))
	for _, t := range assigned {
		have[t.ID] = struct{}{}
	}
	for _, req := range requiredIDs {
		if _, ok := have[req]; !ok {
			return false
		}
	}
	return true
}

func toPageTags(records []db.TagRecord) []PageTag {
	out := make([]PageTag, 0, len(records))
	for _, r := range records {
		out = append(out, PageTag{
			ID:    r.ID,
			Name:  r.Name,
			Slug:  r.Slug,
			Color: r.Color,
		})
	}
	return out
}

type pageIndex struct {
	byID     map[string]db.WikiPageRecord
	children map[string][]db.WikiPageRecord // "" key = root pages
}

func buildPageIndex(all []db.WikiPageRecord) pageIndex {
	byID := make(map[string]db.WikiPageRecord, len(all))
	children := make(map[string][]db.WikiPageRecord)
	for _, rec := range all {
		byID[rec.ID] = rec
		parentKey := ""
		if rec.ParentPageID != nil {
			parentKey = *rec.ParentPageID
		}
		children[parentKey] = append(children[parentKey], rec)
	}
	return pageIndex{byID: byID, children: children}
}

func (idx pageIndex) validateMoveTarget(pageID, targetParentID string) error {
	if targetParentID == pageID {
		return fmt.Errorf("%w: cannot move a page under itself or one of its descendants", ErrValidation)
	}
	if _, ok := idx.byID[targetParentID]; !ok {
		return fmt.Errorf("%w: target parent page %q not found", ErrValidation, targetParentID)
	}
	// Walk ancestors of targetParentID; if we encounter pageID, moving would create a cycle.
	seen := map[string]struct{}{pageID: {}}
	curr := targetParentID
	for curr != "" {
		if _, isCycle := seen[curr]; isCycle {
			return fmt.Errorf("%w: cannot move a page under itself or one of its descendants", ErrValidation)
		}
		seen[curr] = struct{}{}
		rec, ok := idx.byID[curr]
		if !ok || rec.ParentPageID == nil {
			break
		}
		curr = *rec.ParentPageID
	}
	return nil
}

func (idx pageIndex) breadcrumbsOf(id string) []PageBreadcrumb {
	var chain []db.WikiPageRecord
	seen := make(map[string]struct{})
	curr := id
	for curr != "" {
		if _, visited := seen[curr]; visited {
			break
		}
		seen[curr] = struct{}{}
		rec, ok := idx.byID[curr]
		if !ok {
			break
		}
		chain = append(chain, rec)
		if rec.ParentPageID == nil {
			break
		}
		curr = *rec.ParentPageID
	}
	// Reverse chain so root is first.
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}

	crumbs := make([]PageBreadcrumb, 0, len(chain))
	pathParts := make([]string, 0, len(chain))
	for _, rec := range chain {
		pathParts = append(pathParts, rec.Slug)
		crumbs = append(crumbs, PageBreadcrumb{
			ID:    rec.ID,
			Title: rec.Title,
			Slug:  rec.Slug,
			Path:  strings.Join(pathParts, "/"),
		})
	}
	return crumbs
}

func (idx pageIndex) pathOf(id string) string {
	crumbs := idx.breadcrumbsOf(id)
	if len(crumbs) == 0 {
		return ""
	}
	return crumbs[len(crumbs)-1].Path
}

func (idx pageIndex) subtreeIDs(rootID string) []string {
	if _, ok := idx.byID[rootID]; !ok {
		return nil
	}
	var out []string
	var walk func(string)
	walk = func(id string) {
		out = append(out, id)
		for _, child := range idx.children[id] {
			walk(child.ID)
		}
	}
	walk(rootID)
	return out
}

func (idx pageIndex) redirectChangesForSubtree(rootID, newPrefix string) db.WikiRedirectChanges {
	oldPrefix := idx.pathOf(rootID)
	if oldPrefix == "" || oldPrefix == newPrefix {
		return db.WikiRedirectChanges{}
	}
	var changes db.WikiRedirectChanges
	for _, nodeID := range idx.subtreeIDs(rootID) {
		oldPath := idx.pathOf(nodeID)
		newPath := newPrefix + strings.TrimPrefix(oldPath, oldPrefix)
		changes.Add = append(changes.Add, db.WikiPathRedirect{
			OldPath: oldPath,
			PageID:  nodeID,
		})
		changes.Clear = append(changes.Clear, newPath)
	}
	return changes
}

func (idx pageIndex) redirectChangesForReparentedChildren(deletedID string) db.WikiRedirectChanges {
	target, ok := idx.byID[deletedID]
	if !ok || len(idx.children[deletedID]) == 0 {
		return db.WikiRedirectChanges{}
	}
	newParentPrefix := ""
	if target.ParentPageID != nil {
		newParentPrefix = idx.pathOf(*target.ParentPageID)
	}
	var combined db.WikiRedirectChanges
	for _, child := range idx.children[deletedID] {
		newChildPrefix := child.Slug
		if newParentPrefix != "" {
			newChildPrefix = newParentPrefix + "/" + child.Slug
		}
		childChanges := idx.redirectChangesForSubtree(child.ID, newChildPrefix)
		combined.Add = append(combined.Add, childChanges.Add...)
		combined.Clear = append(combined.Clear, childChanges.Clear...)
	}
	return combined
}

func (idx pageIndex) toPage(id string) Page {
	rec := idx.byID[id]
	crumbs := idx.breadcrumbsOf(id)
	fullPath := ""
	if len(crumbs) > 0 {
		fullPath = crumbs[len(crumbs)-1].Path
	}
	return Page{
		ID:           rec.ID,
		Title:        rec.Title,
		Slug:         rec.Slug,
		Path:         fullPath,
		Body:         rec.Body,
		ParentPageID: rec.ParentPageID,
		Breadcrumbs:  crumbs,
		ChildCount:   len(idx.children[rec.ID]),
		Tags:         []PageTag{},
		Mentions:     []ResolvedMention{},
		LastEditedBy: toPageEditor(rec),
		CreatedAt:    rec.CreatedAt,
		UpdatedAt:    rec.UpdatedAt,
	}
}

func (idx pageIndex) buildTree(
	parentID, parentPath string,
	tagsByPage map[string][]db.TagRecord,
	filterTagIDs []string,
) []PageTreeItem {
	kids := idx.children[parentID]
	if len(kids) == 0 {
		return []PageTreeItem{}
	}
	out := make([]PageTreeItem, 0, len(kids))
	for _, rec := range kids {
		itemPath := rec.Slug
		if parentPath != "" {
			itemPath = parentPath + "/" + rec.Slug
		}
		childItems := idx.buildTree(rec.ID, itemPath, tagsByPage, filterTagIDs)
		assigned := tagsByPage[rec.ID]
		if len(filterTagIDs) > 0 && !pageHasAllTags(assigned, filterTagIDs) && len(childItems) == 0 {
			continue
		}
		out = append(out, PageTreeItem{
			ID:           rec.ID,
			Title:        rec.Title,
			Slug:         rec.Slug,
			Path:         itemPath,
			ParentPageID: rec.ParentPageID,
			Tags:         toPageTags(assigned),
			ChildCount:   len(childItems),
			Children:     childItems,
		})
	}
	return out
}

func toPageEditor(rec db.WikiPageRecord) *PageEditor {
	if rec.LastEditedBy == nil || *rec.LastEditedBy == "" {
		return nil
	}
	return &PageEditor{
		ID:          *rec.LastEditedBy,
		DisplayName: rec.LastEditedByName,
		Email:       rec.LastEditedByEmail,
	}
}

func validateTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", fmt.Errorf("%w: title is required", ErrValidation)
	}
	if len(title) > maxTitleLength {
		return "", fmt.Errorf("%w: title must be at most %d characters", ErrValidation, maxTitleLength)
	}
	return title, nil
}

func validateSlug(raw string) (string, error) {
	slug := strings.ToLower(strings.TrimSpace(raw))
	if slug == "" {
		return "", fmt.Errorf("%w: slug is required", ErrValidation)
	}
	if slug == reservedSlug {
		return "", fmt.Errorf("%w: slug %q is reserved", ErrValidation, reservedSlug)
	}
	if len(slug) > maxSlugLength {
		return "", fmt.Errorf("%w: slug must be at most %d characters", ErrValidation, maxSlugLength)
	}
	if strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") {
		return "", fmt.Errorf("%w: slug must start and end with an alphanumeric character", ErrValidation)
	}
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return "", fmt.Errorf("%w: slug may only contain lowercase letters, digits, and hyphens", ErrValidation)
	}
	return slug, nil
}

func slugifyTitle(title string) string {
	var b strings.Builder
	lastHyphen := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastHyphen = false
		} else if unicode.IsSpace(r) || r == '-' || r == '_' || r == '/' || unicode.IsPunct(r) {
			if !lastHyphen && b.Len() > 0 {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > maxSlugLength {
		slug = strings.TrimRight(slug[:maxSlugLength], "-")
	}
	return slug
}
