package web

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// User is someone the admin has added, or who has opened the plugin.
type User struct {
	ID      int    `json:"id"` // 0 until someone added by name first visits
	Name    string `json:"name"`
	Allowed bool   `json:"allowed"`
}

// Users stores the access list. Update's function may run more than once.
type Users interface {
	List(ctx context.Context) ([]User, error)
	Update(ctx context.Context, change func([]User) []User) error
}

// maxUsers bounds the list; visitors beyond it aren't recorded.
const maxUsers = 1000

type viewer struct {
	id    int
	name  string
	admin bool
}

// viewerOf reads the headers Silo sets from its own session.
func viewerOf(r *http.Request) viewer {
	id, _ := strconv.Atoi(strings.TrimSpace(r.Header.Get("X-Silo-User-Id")))
	return viewer{
		id:   id,
		name: strings.TrimSpace(r.Header.Get("X-Silo-User-Name")),
		// Hosts that predate viewer headers send no ID.
		admin: id <= 0 || strings.EqualFold(r.Header.Get("X-Silo-User-Role"), "admin"),
	}
}

// find matches by account ID, or by username for someone added in advance.
func find(list []User, id int, name string) int {
	if id > 0 {
		if i := slices.IndexFunc(list, func(u User) bool { return u.ID == id }); i >= 0 {
			return i
		}
	}
	if name == "" {
		return -1
	}
	return slices.IndexFunc(list, func(u User) bool {
		return strings.EqualFold(u.Name, name) && (u.ID == 0 || id == 0)
	})
}

// allowed also records new visitors, so the admin can tick them. It refuses
// when the list can't be read.
func (h *Handler) allowed(ctx context.Context, v viewer) bool {
	if v.admin || h.Access() == "everyone" {
		return true
	}
	list, err := h.Users.List(ctx)
	if err != nil {
		return false
	}
	i := find(list, v.id, v.name)
	if i < 0 || list[i].ID != v.id || (v.name != "" && list[i].Name != v.name) {
		_ = h.Users.Update(ctx, func(l []User) []User {
			if i := find(l, v.id, v.name); i >= 0 {
				l[i].ID = v.id
				if v.name != "" {
					l[i].Name = v.name
				}
			} else if len(l) < maxUsers {
				l = append(l, User{ID: v.id, Name: v.name})
			}
			return l
		})
	}
	return i >= 0 && list[i].Allowed
}

// access serves the admin's Manage access panel.
func (h *Handler) access(w http.ResponseWriter, r *http.Request) {
	if !viewerOf(r).admin {
		fail(w, http.StatusForbidden, "only Silo admins can manage access")
		return
	}
	ctx := r.Context()
	if r.Method == http.MethodPost {
		// A cross-site form can't send JSON, so this blocks CSRF.
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			fail(w, http.StatusUnsupportedMediaType, "send the request as JSON")
			return
		}
		var in User
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
			fail(w, http.StatusBadRequest, "bad request")
			return
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.ID <= 0 && (in.Name == "" || len(in.Name) > 200) {
			fail(w, http.StatusBadRequest, "enter a username")
			return
		}
		err := h.Users.Update(ctx, func(l []User) []User {
			i := find(l, in.ID, in.Name)
			// Adding by name should also find someone who has already visited.
			if i < 0 && in.ID <= 0 {
				i = slices.IndexFunc(l, func(u User) bool { return strings.EqualFold(u.Name, in.Name) })
			}
			if i >= 0 {
				l[i].Allowed = in.Allowed
			} else if len(l) < maxUsers {
				l = append(l, in)
			}
			return l
		})
		if err != nil {
			fail(w, http.StatusBadGateway, "Silo couldn't save the change: "+err.Error())
			return
		}
	}
	list, err := h.Users.List(ctx)
	if err != nil {
		fail(w, http.StatusBadGateway, "Silo couldn't load the access list: "+err.Error())
		return
	}
	if list == nil {
		list = []User{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list, "everyone": h.Access() == "everyone"})
}
