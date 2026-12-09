package policy

import (
	"context"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/google/uuid"
)

const (
	UsersRead            = "users.read"
	UsersManage          = "users.manage"
	RegistrationsReview  = "registrations.review"
	ApplicationsRead     = "applications.read"
	ApplicationsManage   = "applications.manage"
	SecurityAudit        = "security.audit"
	SystemSettings       = "system.settings"
)

// AllPermissions is the canonical admin permission set.
var AllPermissions = []string{
	UsersRead,
	UsersManage,
	RegistrationsReview,
	ApplicationsRead,
	ApplicationsManage,
	SecurityAudit,
	SystemSettings,
}

type Service struct {
	Store *db.Store
}

func (s *Service) Allow(user db.User, permission string) bool {
	if user.IsAdmin {
		return true
	}
	for _, p := range user.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

func (s *Service) HasAnyAdminAccess(user db.User) bool {
	return user.IsAdmin || len(user.Permissions) > 0
}

func (s *Service) LoadPermissions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	if s == nil || s.Store == nil {
		return nil, nil
	}
	return s.Store.ListUserPermissions(ctx, userID)
}

// EnsureDefaultRoles creates the full-permission "admin" role and attaches it to is_admin users.
func (s *Service) EnsureDefaultRoles(ctx context.Context) error {
	if s == nil || s.Store == nil {
		return nil
	}
	role, err := s.Store.EnsureAdminRole(ctx, "admin", AllPermissions)
	if err != nil {
		return err
	}
	admins, err := s.Store.ListAdminUsers(ctx)
	if err != nil {
		return err
	}
	for _, u := range admins {
		if err := s.Store.AssignUserRole(ctx, u.ID, role.ID); err != nil {
			return err
		}
	}
	return nil
}
