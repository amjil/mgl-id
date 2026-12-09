package admin

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/amjil/mgl-id/internal/db"
	"github.com/amjil/mgl-id/internal/domain/audit"
	"github.com/amjil/mgl-id/internal/domain/oauth"
	"github.com/amjil/mgl-id/internal/domain/registration"
	mw "github.com/amjil/mgl-id/internal/http/middleware"
	"github.com/amjil/mgl-id/internal/http/web"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type Handler struct {
	Store      *db.Store
	ClientRepo *oauth.ClientRepo
	Provider   *oauth.Provider
	Reviews    *registration.Service
	Audit      *audit.Service
}

func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	web.Render(w, r, "admin_home.html", web.PageData{
		Title:      "ᠬᠢᠨᠠᠯᠲᠠ",
		User:       u,
		Active:     "admin-home",
		AdminShell: true,
		Data: map[string]any{
			"CanUsers":         u.Allow("users.read") || u.Allow("users.manage"),
			"CanRegistrations": u.Allow("registrations.review"),
			"CanClients":       u.Allow("applications.read") || u.Allow("applications.manage"),
			"CanAudit":         u.Allow("security.audit"),
		},
	})
}

func (h *Handler) Users(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	q := r.URL.Query().Get("q")
	list, err := h.Store.ListUsers(r.Context(), q)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	web.Render(w, r, "admin_users.html", web.PageData{
		Title:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠴᠢ",
		User:       u,
		Active:     "admin-users",
		AdminShell: true,
		Form:       map[string]string{"q": q},
		Data:       list,
		Flash:      r.URL.Query().Get("flash"),
	})
}

func (h *Handler) DisableUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	actor, _ := mw.UserFrom(r.Context())
	_ = h.Store.SetUserStatus(r.Context(), id, "disabled")
	if h.Audit != nil {
		_ = h.Audit.Log(r.Context(), "admin.user.status", audit.Attrs{
			ActorID:      audit.UUIDPtr(actor.ID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(id),
			IP:           clientIP(r),
			Metadata:     map[string]any{"status": "disabled"},
		})
	}
	http.Redirect(w, r, "/admin/users?flash=ok", http.StatusSeeOther)
}

func (h *Handler) EnableUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	actor, _ := mw.UserFrom(r.Context())
	_ = h.Store.SetUserStatus(r.Context(), id, "active")
	if h.Audit != nil {
		_ = h.Audit.Log(r.Context(), "admin.user.status", audit.Attrs{
			ActorID:      audit.UUIDPtr(actor.ID),
			ResourceType: "user",
			ResourceID:   audit.UUIDPtr(id),
			IP:           clientIP(r),
			Metadata:     map[string]any{"status": "active"},
		})
	}
	http.Redirect(w, r, "/admin/users?flash=ok", http.StatusSeeOther)
}

func (h *Handler) Registrations(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if h.Reviews == nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	list, err := h.Reviews.ListPending(r.Context())
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	web.Render(w, r, "admin_registrations.html", web.PageData{
		Title:      "ᠪᠦᠷᠢᠳᠬᠡᠯ ᠰᠢᠨᠵᠢᠯᠭᠡ",
		User:       u,
		Active:     "admin-registrations",
		AdminShell: true,
		Data:       list,
		Flash:      r.URL.Query().Get("flash"),
	})
}

func (h *Handler) ApproveRegistration(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || h.Reviews == nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	actor, _ := mw.UserFrom(r.Context())
	reason := strings.TrimSpace(r.FormValue("reason"))
	if err := h.Reviews.Approve(r.Context(), id, actor.ID, reason, clientIP(r)); err != nil {
		http.Redirect(w, r, "/admin/registrations?flash=err", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/registrations?flash=ok", http.StatusSeeOther)
}

func (h *Handler) RejectRegistration(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || h.Reviews == nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	actor, _ := mw.UserFrom(r.Context())
	reason := strings.TrimSpace(r.FormValue("reason"))
	if err := h.Reviews.Reject(r.Context(), id, actor.ID, reason, clientIP(r)); err != nil {
		http.Redirect(w, r, "/admin/registrations?flash=err", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/registrations?flash=ok", http.StatusSeeOther)
}

func (h *Handler) AuditLogs(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	list, err := h.Store.ListAuditLogs(r.Context(), 200)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	web.Render(w, r, "admin_audit.html", web.PageData{
		Title:      "Audit",
		User:       u,
		Active:     "admin-audit",
		AdminShell: true,
		Data:       list,
	})
}

func (h *Handler) ListClients(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	list, err := h.ClientRepo.List(r.Context())
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	flash := ""
	switch r.URL.Query().Get("flash") {
	case "synced":
		flash = "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ᠎ᠶᠢᠨ ᠲᠣᠬᠢᠷᠠᠭᠤᠯᠭ᠎ᠠ ᠰᠢᠨᠡᠴᠢᠯᠡᠭᠳᠡᠪᠡ᠃"
	case "saved":
		flash = "ᠬᠠᠳᠠᠭᠠᠯᠠᠪᠠ᠃"
	}
	web.Render(w, r, "admin_clients.html", web.PageData{
		Title:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
		User:       u,
		Active:     "admin-clients",
		AdminShell: true,
		Data: map[string]any{
			"Clients": list,
			"Created": nil,
		},
		Flash: flash,
		Form:  map[string]string{},
	})
}

func (h *Handler) SyncClients(w http.ResponseWriter, r *http.Request) {
	seeded, err := oauth.SeedProductClients(r.Context(), h.ClientRepo)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = h.Provider.ReloadClients(r.Context())
	_ = seeded
	http.Redirect(w, r, "/admin/clients?flash=synced", http.StatusSeeOther)
}

func (h *Handler) CreateClient(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	uris := splitURIs(r.FormValue("redirect_uris"))
	secret, err := randomSecret(24)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	rec, err := h.ClientRepo.Create(r.Context(), name, uris, secret)
	if err != nil {
		list, _ := h.ClientRepo.List(r.Context())
		web.Render(w, r, "admin_clients.html", web.PageData{
			Title:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
			User:       u,
			Active:     "admin-clients",
			AdminShell: true,
			Error:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ ᠡᠭᠦᠰᠬᠡᠵᠤ ᠴᠢᠳᠠᠭᠰᠠᠨ ᠦᠭᠡᠢ᠃",
			Data:       map[string]any{"Clients": list, "Created": nil},
			Form:       map[string]string{"name": name, "redirect_uris": r.FormValue("redirect_uris")},
		})
		return
	}
	_ = h.Provider.ReloadClients(r.Context())
	if h.Audit != nil {
		_ = h.Audit.Log(r.Context(), "admin.client.create", audit.Attrs{
			ActorID:      audit.UUIDPtr(u.ID),
			ResourceType: "oauth_client",
			IP:           clientIP(r),
			Metadata:     map[string]any{"client_id": rec.ID, "name": rec.Name},
		})
	}
	list, _ := h.ClientRepo.List(r.Context())
	web.Render(w, r, "admin_clients.html", web.PageData{
		Title:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
		User:       u,
		Active:     "admin-clients",
		AdminShell: true,
		Flash:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ ᠡᠭᠦᠰᠭᠡᠪᠡ᠃ ᠨᠢᠭᠤᠴᠠ ᠲᠦᠯᠬᠢᠭᠦᠷ ᠭᠠᠭᠴᠠ ᠨᠢᠭᠡᠨ ᠦᠵᠡᠭᠦᠯᠦᠨ᠎ᠡ᠃",
		Data: map[string]any{
			"Clients": list,
			"Created": map[string]string{"id": rec.ID, "secret": secret, "name": rec.Name},
		},
		Form: map[string]string{},
	})
}

func (h *Handler) UpdateClientRedirects(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	uris := splitURIs(r.FormValue("redirect_uris"))
	if err := h.ClientRepo.UpdateRedirectURIs(r.Context(), id, uris); err != nil {
		http.Error(w, "update failed", http.StatusBadRequest)
		return
	}
	_ = h.Provider.ReloadClients(r.Context())
	http.Redirect(w, r, "/admin/clients?flash=saved", http.StatusSeeOther)
}

func (h *Handler) RotateClient(w http.ResponseWriter, r *http.Request) {
	u, _ := mw.UserFrom(r.Context())
	id := chi.URLParam(r, "id")
	secret, err := randomSecret(24)
	if err != nil {
		http.Error(w, "error", http.StatusInternalServerError)
		return
	}
	if err := h.ClientRepo.RotateSecret(r.Context(), id, secret); err != nil {
		http.Error(w, "rotate failed", http.StatusBadRequest)
		return
	}
	_ = h.Provider.ReloadClients(r.Context())
	rec, _ := h.ClientRepo.GetByID(r.Context(), id)
	list, _ := h.ClientRepo.List(r.Context())
	web.Render(w, r, "admin_clients.html", web.PageData{
		Title:      "ᠬᠡᠷᠡᠭᠯᠡᠭᠡ",
		User:       u,
		Active:     "admin-clients",
		AdminShell: true,
		Flash:      "ᠨᠢᠭᠤᠴᠠ ᠲᠦᠯᠬᠢᠭᠦᠷ ᠰᠢᠨᠡᠴᠢᠯᠡᠭᠳᠡᠪᠡ᠃",
		Data: map[string]any{
			"Clients": list,
			"Created": map[string]string{"id": rec.ID, "secret": secret, "name": rec.Name},
		},
		Form: map[string]string{},
	})
}

func splitURIs(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func randomSecret(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i >= 0 {
		return host[:i]
	}
	return host
}
