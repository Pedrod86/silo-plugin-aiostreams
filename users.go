package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"

	"silo-plugin-aiostreams/web"
)

const usersKey = "users"

// hostUsers keeps the access list in Silo's encrypted plugin storage.
type hostUsers struct{ mu sync.Mutex }

var errNoHost = errors.New("the Silo host isn't ready yet, try again")

func decodeUsers(b []byte) ([]web.User, error) {
	var l []web.User
	if len(b) == 0 {
		return l, nil
	}
	return l, json.Unmarshal(b, &l)
}

func (s *hostUsers) List(ctx context.Context) ([]web.User, error) {
	h := runtime.Host()
	if h == nil {
		return nil, errNoHost
	}
	b, _, err := h.ReadInstanceState(ctx, usersKey)
	if err != nil {
		return nil, err
	}
	return decodeUsers(b)
}

func (s *hostUsers) Update(ctx context.Context, change func([]web.User) []web.User) error {
	h := runtime.Host()
	if h == nil {
		return errNoHost
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	apply := func(current []byte, _ bool) ([]byte, error) {
		l, err := decodeUsers(current)
		if err != nil {
			return nil, err
		}
		return json.Marshal(change(l))
	}
	err := h.UpdateInstanceState(ctx, usersKey, apply)
	if !errors.Is(err, runtimehost.ErrInstanceStateUnversioned) {
		return err
	}
	// Older hosts don't version state; the mutex covers this process.
	b, found, err := h.ReadInstanceState(ctx, usersKey)
	if err != nil {
		return err
	}
	if b, err = apply(b, found); err != nil {
		return err
	}
	return h.WriteInstanceState(ctx, usersKey, b)
}
