package mieru

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

func (s *Store) gateRequest(ctx context.Context, method, path string, body, result any) (int, error) {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	token := s.getAdminToken()
	if token == "" {
		return 0, errors.New("Gate token unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, method, s.adminURL+path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (s *Store) managedStatus(ctx context.Context) (bool, error) {
	var status struct {
		Mita struct {
			ProxyRunning *bool `json:"proxy_running"`
		} `json:"mita"`
	}
	code, err := s.gateRequest(ctx, http.MethodGet, "/status", nil, &status)
	if err != nil || code != http.StatusOK || status.Mita.ProxyRunning == nil {
		return false, errors.New("Gate did not confirm Mita status")
	}
	return *status.Mita.ProxyRunning, nil
}

func (s *Store) gateUsers(ctx context.Context) ([]string, error) {
	var config struct {
		Users json.RawMessage `json:"users"`
	}
	code, err := s.gateRequest(ctx, http.MethodGet, "/config", nil, &config)
	if err != nil || code != http.StatusOK || len(config.Users) == 0 {
		return nil, errors.New("Gate did not confirm Mieru users")
	}
	var users []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(config.Users, &users); err != nil {
		return nil, errors.New("invalid Gate Mieru users")
	}
	names := make([]string, 0, len(users))
	for _, user := range users {
		if user.Name == "" {
			return nil, errors.New("invalid Gate Mieru user")
		}
		names = append(names, user.Name)
	}
	return names, nil
}

// confirmPendingUser reports whether Gate holds the exact pending credential.
// A missing user is not an ownership mismatch: it lets a failed creation or an
// interrupted revocation clean up locally without touching another credential.
func (s *Store) confirmPendingUser(ctx context.Context, user MieruUser) (bool, error) {
	code, err := s.gateRequest(ctx, http.MethodPost, "/profiles/export", map[string]string{
		"username": user.Name, "password": user.Password, "server_host": s.server,
	}, nil)
	if err != nil {
		return false, err
	}
	switch code {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	case http.StatusUnauthorized:
		return false, errors.New("Gate rejected ownership of the pending Mieru credential")
	default:
		return false, fmt.Errorf("Gate did not confirm ownership of the pending Mieru user (status %d)", code)
	}
}

func (s *Store) setProxyRunning(ctx context.Context, wantRunning bool) error {
	action := "stop"
	if wantRunning {
		action = "start"
	}
	code, err := s.gateRequest(ctx, http.MethodPost, "/service", map[string]string{"action": action}, nil)
	if err != nil || code != http.StatusOK {
		return fmt.Errorf("Gate could not %s Mita", action)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if running, err := s.managedStatus(ctx); err == nil && running == wantRunning {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("Mita did not reach the requested state after %s", action)
		case <-ticker.C:
		}
	}
}

// addManagedUser is called with the store locked. Pending credentials stay
// private until Gate ownership and live proxy status are both confirmed.
func (s *Store) addManagedUser(ctx context.Context, name string, user MieruUser, exists bool) error {
	if exists && !user.Pending {
		return nil
	}
	if !exists {
		running, err := s.managedStatus(ctx)
		if err != nil {
			return err
		}
		if !running {
			names, err := s.gateUsers(ctx)
			if err != nil {
				return err
			}
			if len(names) != 0 || len(s.users) != 0 {
				return errors.New("Mita is stopped with existing or unresolved users")
			}
		}

		var password [16]byte
		if _, err := rand.Read(password[:]); err != nil {
			return err
		}
		user = MieruUser{Name: name, Password: hex.EncodeToString(password[:]), CreatedAt: time.Now().UTC(), Pending: true}
		s.users[name] = user
		if err := s.save(); err != nil {
			delete(s.users, name)
			return err
		}
		if err := s.syncAddUser(ctx, name, user.Password); err != nil {
			// A lost response can leave the mutation applied. Match the exact
			// stored credential before adopting or deleting any Gate user.
			present, verifyErr := s.confirmPendingUser(ctx, user)
			if verifyErr != nil {
				return errors.Join(err, verifyErr)
			}
			if !present {
				delete(s.users, name)
				return errors.Join(err, s.save())
			}
		}
	} else {
		present, err := s.confirmPendingUser(ctx, user)
		if err != nil {
			return err
		}
		if !present {
			return errors.New("pending Mieru user is absent from Gate")
		}
	}

	if err := s.activateManagedUser(ctx, user); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if rollbackErr := s.prepareManagedRemoval(cleanup, user); rollbackErr != nil {
			return errors.Join(err, rollbackErr)
		}
		return errors.Join(err, s.removeUser(cleanup, name))
	}
	return nil
}

func (s *Store) activateManagedUser(ctx context.Context, user MieruUser) error {
	running, err := s.managedStatus(ctx)
	if err != nil {
		return err
	}
	if !running {
		names, err := s.gateUsers(ctx)
		if err != nil {
			return err
		}
		if len(names) != 1 || names[0] != user.Name || len(s.users) != 1 {
			return errors.New("Mita is stopped with other users")
		}
		if err := s.setProxyRunning(ctx, true); err != nil {
			return err
		}
	}
	user.Pending = false
	s.users[user.Name] = user
	if err := s.save(); err != nil {
		user.Pending = true
		s.users[user.Name] = user
		return err
	}
	return nil
}

// prepareManagedRemoval stops an idle proxy before the last managed user is
// deleted, so a deleted credential can never stay live in a stale Mita config.
func (s *Store) prepareManagedRemoval(ctx context.Context, user MieruUser) error {
	if user.Pending {
		present, err := s.confirmPendingUser(ctx, user)
		if err != nil {
			return err
		}
		if !present {
			return nil
		}
	}
	names, err := s.gateUsers(ctx)
	if err != nil {
		return err
	}
	if len(names) == 0 || (len(names) == 1 && names[0] == user.Name) {
		running, err := s.managedStatus(ctx)
		if err != nil {
			return err
		}
		if running {
			return s.setProxyRunning(ctx, false)
		}
	}
	return nil
}
