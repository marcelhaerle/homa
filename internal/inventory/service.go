package inventory

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"homa/internal/db"
)

const (
	defaultTagColor      = "#4c8fd6"
	entityTypeNode       = string(EntityTypeNode)
	entityTypeSubnet     = string(EntityTypeSubnet)
	entityTypeService    = string(EntityTypeService)
	entityTypeDNSZone    = string(EntityTypeDNSZone)
	entityTypeProxyRoute = string(EntityTypeProxyRoute)
)

var (
	// ErrNotFound indicates a requested inventory resource does not exist.
	ErrNotFound = errors.New("resource not found")
	// ErrConflict indicates a uniqueness conflict (such as a duplicate tag slug).
	ErrConflict = errors.New("resource already exists")
	// ErrValidation indicates caller-supplied input violates domain rules.
	ErrValidation = errors.New("validation failed")

	hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	nonSlugPattern  = regexp.MustCompile(`[^a-z0-9]+`)
)

// Tag represents a shared, colored label assignable across inventory entities.
type Tag struct {
	ID        string    `json:"id" doc:"Unique tag identifier"`
	Name      string    `json:"name" doc:"Human-readable tag label"`
	Slug      string    `json:"slug" doc:"Normalized unique tag slug"`
	Color     string    `json:"color" doc:"Hex color (#RRGGBB) for visual grouping"`
	CreatedAt time.Time `json:"created_at" doc:"UTC creation timestamp"`
	UpdatedAt time.Time `json:"updated_at" doc:"UTC last-updated timestamp"`
}

// CreateTagInput specifies fields for creating a shared tag.
type CreateTagInput struct {
	Name  string
	Color string
}

// UpdateTagInput specifies fields for updating an existing shared tag.
type UpdateTagInput struct {
	Name  *string
	Color *string
}

// Service manages hierarchical nodes, shared tags, and Markdown notes.
type Service struct {
	repo                 db.InventoryRepository
	now                  func() time.Time
	dnsChangeHook        func(ctx context.Context, targetID, reason string)
	proxyRouteChangeHook func(ctx context.Context, targetID, reason string)
	entityDeleteHook     func(ctx context.Context, entityType, entityID string)
}

// NewService constructs an inventory Service backed by repo.
func NewService(repo db.InventoryRepository) *Service {
	return &Service{
		repo: repo,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// SetDNSChangeHook registers a callback invoked whenever managed DNS inventory state changes
// for a zone linked to an Automation Target (used to trigger per-target Auto-Sync).
func (s *Service) SetDNSChangeHook(fn func(ctx context.Context, targetID, reason string)) {
	s.dnsChangeHook = fn
}

func (s *Service) notifyDNSChange(ctx context.Context, targetID *string, reason string) {
	if s.dnsChangeHook == nil || targetID == nil || strings.TrimSpace(*targetID) == "" {
		return
	}
	s.dnsChangeHook(ctx, strings.TrimSpace(*targetID), reason)
}

// SetProxyRouteChangeHook registers a callback invoked whenever reverse proxy routes change
// for an Automation Target (used to trigger per-target Auto-Sync).
func (s *Service) SetProxyRouteChangeHook(fn func(ctx context.Context, targetID, reason string)) {
	s.proxyRouteChangeHook = fn
}

func (s *Service) notifyProxyRouteChange(ctx context.Context, targetID *string, reason string) {
	if s.proxyRouteChangeHook == nil || targetID == nil || strings.TrimSpace(*targetID) == "" {
		return
	}
	s.proxyRouteChangeHook(ctx, strings.TrimSpace(*targetID), reason)
}

// SetEntityDeleteHook registers a callback invoked after an Entity is deleted
// (including cascaded child Entities such as Services on a deleted Node).
func (s *Service) SetEntityDeleteHook(fn func(ctx context.Context, entityType, entityID string)) {
	s.entityDeleteHook = fn
}

func (s *Service) notifyEntityDeleted(ctx context.Context, entityType EntityType, entityID string) {
	if s.entityDeleteHook == nil || strings.TrimSpace(entityID) == "" {
		return
	}
	s.entityDeleteHook(ctx, string(entityType), strings.TrimSpace(entityID))
}

// CreateTag validates and persists a new shared tag.
func (s *Service) CreateTag(ctx context.Context, input CreateTagInput) (Tag, error) {
	name, slug, err := validateTagName(input.Name)
	if err != nil {
		return Tag{}, err
	}

	color, err := normalizeHexColor(input.Color)
	if err != nil {
		return Tag{}, err
	}

	now := s.now()
	rec, err := s.repo.CreateTag(ctx, db.TagRecord{
		ID:        uuid.NewString(),
		Name:      name,
		Slug:      slug,
		Color:     color,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return Tag{}, fmt.Errorf("%w: tag %q already exists", ErrConflict, name)
		}
		return Tag{}, err
	}

	return toTag(rec), nil
}

// ListTags returns all shared tags ordered by name.
func (s *Service) ListTags(ctx context.Context) ([]Tag, error) {
	records, err := s.repo.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	return toTags(records), nil
}

// UpdateTag updates an existing shared tag's name and/or color.
func (s *Service) UpdateTag(ctx context.Context, id string, input UpdateTagInput) (Tag, error) {
	existing, err := s.repo.GetTagByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Tag{}, ErrNotFound
		}
		return Tag{}, err
	}

	name := existing.Name
	slug := existing.Slug
	if input.Name != nil {
		trimmed, nextSlug, nameErr := validateTagName(*input.Name)
		if nameErr != nil {
			return Tag{}, nameErr
		}
		name = trimmed
		slug = nextSlug
	}

	color := existing.Color
	if input.Color != nil {
		normalized, colorErr := normalizeHexColor(*input.Color)
		if colorErr != nil {
			return Tag{}, colorErr
		}
		color = normalized
	}

	updated, err := s.repo.UpdateTag(ctx, db.TagRecord{
		ID:        existing.ID,
		Name:      name,
		Slug:      slug,
		Color:     color,
		CreatedAt: existing.CreatedAt,
		UpdatedAt: s.now(),
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			return Tag{}, fmt.Errorf("%w: tag %q already exists", ErrConflict, name)
		}
		if errors.Is(err, db.ErrNotFound) {
			return Tag{}, ErrNotFound
		}
		return Tag{}, err
	}

	return toTag(updated), nil
}

// DeleteTag removes a shared tag by ID.
func (s *Service) DeleteTag(ctx context.Context, id string) error {
	deleted, err := s.repo.DeleteTag(ctx, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}

func validateTagName(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 64 {
		return "", "", fmt.Errorf("%w: tag name must be between 1 and 64 characters", ErrValidation)
	}
	slug := slugify(trimmed)
	if slug == "" {
		return "", "", fmt.Errorf("%w: tag name must include alphanumeric characters", ErrValidation)
	}
	return trimmed, slug, nil
}

func slugify(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	collapsed := nonSlugPattern.ReplaceAllString(lower, "-")
	return strings.Trim(collapsed, "-")
}

func normalizeHexColor(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultTagColor, nil
	}
	if !hexColorPattern.MatchString(trimmed) {
		return "", fmt.Errorf("%w: color must be a 6-digit hex code like #4c8fd6", ErrValidation)
	}
	return strings.ToLower(trimmed), nil
}

func toTag(rec db.TagRecord) Tag {
	return Tag{
		ID:        rec.ID,
		Name:      rec.Name,
		Slug:      rec.Slug,
		Color:     rec.Color,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
	}
}

func toTags(records []db.TagRecord) []Tag {
	tags := make([]Tag, 0, len(records))
	for _, rec := range records {
		tags = append(tags, toTag(rec))
	}
	return tags
}
