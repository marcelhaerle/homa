package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"homa/internal/db"
)

const defaultProvisionedRole = "user"

type externalUserInput struct {
	AuthSource      string
	ExternalSubject string
	Email           string
	DisplayName     string
	AutoProvision   bool
	DefaultRole     string
}

func (s *Service) resolveOrProvisionExternalUser(ctx context.Context, in externalUserInput) (db.UserRecord, error) {
	if in.ExternalSubject != "" {
		if existing, err := s.repo.GetUserByExternalSubject(ctx, in.ExternalSubject); err == nil {
			return existing, nil
		} else if !errors.Is(err, db.ErrNotFound) {
			return db.UserRecord{}, err
		}
	}

	if in.Email != "" {
		if existing, err := s.repo.GetUserByEmail(ctx, in.Email); err == nil {
			// Prevent account takeover if this account is already bound to a different external identity.
			if existing.ExternalSubject != "" && existing.ExternalSubject != in.ExternalSubject {
				return db.UserRecord{}, fmt.Errorf("%w: account is already linked to a different external identity", ErrUnauthorized)
			}
			if existing.ExternalSubject == "" && in.ExternalSubject != "" {
				linked, linkErr := s.repo.LinkUserExternalSubject(ctx, existing.ID, in.ExternalSubject, s.now())
				if linkErr != nil {
					return db.UserRecord{}, linkErr
				}
				return linked, nil
			}
			return existing, nil
		} else if !errors.Is(err, db.ErrNotFound) {
			return db.UserRecord{}, err
		}
	}

	if !in.AutoProvision {
		return db.UserRecord{}, ErrAutoProvisionDisabled
	}

	role, err := normalizeDefaultRole(in.DefaultRole)
	if err != nil {
		role = defaultProvisionedRole
	}

	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = localPartOfEmail(in.Email)
	}

	now := s.now()
	created, err := s.repo.CreateUser(ctx, db.UserRecord{
		ID:              uuid.NewString(),
		Email:           in.Email,
		DisplayName:     displayName,
		PasswordHash:    "",
		Role:            role,
		AuthSource:      in.AuthSource,
		ExternalSubject: in.ExternalSubject,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		if errors.Is(err, db.ErrConflict) {
			// Handle concurrent first-request race gracefully.
			if in.ExternalSubject != "" {
				if existing, getErr := s.repo.GetUserByExternalSubject(ctx, in.ExternalSubject); getErr == nil {
					return existing, nil
				}
			}
			if in.Email != "" {
				if existing, getErr := s.repo.GetUserByEmail(ctx, in.Email); getErr == nil {
					if existing.ExternalSubject == "" || existing.ExternalSubject == in.ExternalSubject {
						return existing, nil
					}
					return db.UserRecord{}, fmt.Errorf("%w: account is already linked to a different external identity", ErrUnauthorized)
				}
			}
		}
		return db.UserRecord{}, err
	}
	return created, nil
}

func normalizeDefaultRole(raw string) (string, error) {
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	if trimmed == "" {
		return defaultProvisionedRole, nil
	}
	if trimmed != "user" && trimmed != "admin" {
		return "", fmt.Errorf("%w: default_role must be \"user\" or \"admin\"", ErrValidation)
	}
	return trimmed, nil
}

func localPartOfEmail(email string) string {
	if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
		return local
	}
	return email
}
