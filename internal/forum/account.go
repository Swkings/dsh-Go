package forum

import (
	"context"
	"errors"
	"net/http"
)

type Status struct {
	SignedIn bool   `json:"signedIn"`
	Waiting  bool   `json:"waiting"`
	User     *User  `json:"user,omitempty"`
	Owner    int    `json:"owner"`
	Problem  string `json:"problem"`
}

type User struct {
	ID             int    `json:"id"`
	Username       string `json:"username"`
	Name           string `json:"name"`
	Unread         int    `json:"unread"`
	TrustLevel     int    `json:"trustLevel"`
	CanCreateTopic bool   `json:"canCreateTopic"`
	Admin          bool   `json:"admin"`
	Moderator      bool   `json:"moderator"`
}

type wireUser struct {
	ID         int    `json:"id"`
	Username   string `json:"username"`
	Name       string `json:"name"`
	Unread     int    `json:"unread_notifications"`
	High       int    `json:"unread_high_priority_notifications"`
	Total      *int   `json:"all_unread_notifications_count"`
	TrustLevel int    `json:"trust_level"`
	CanCreate  *bool  `json:"can_create_topic"`
	Admin      bool   `json:"admin"`
	Moderator  bool   `json:"moderator"`
}

func (c Client) currentUser(ctx context.Context) (User, error) {
	var result struct {
		wireUser
		Current *wireUser `json:"current_user"`
	}
	if err := c.get(ctx, "/session/current.json", nil, &result); err != nil {
		if errors.Is(err, errForbidden) || errors.Is(err, errNotFound) {
			return User{}, errExpired
		}
		return User{}, err
	}
	u := result.wireUser
	if result.Current != nil {
		u = *result.Current
	}
	if u.Username == "" {
		return User{}, errExpired
	}
	if u.ID <= 0 {
		return User{}, errFormat
	}
	unread := u.Unread + u.High
	if u.Total != nil {
		unread = *u.Total
	}
	return User{ID: u.ID, Username: u.Username, Name: u.Name, Unread: unread, TrustLevel: u.TrustLevel,
		CanCreateTopic: u.CanCreate == nil || *u.CanCreate, Admin: u.Admin, Moderator: u.Moderator}, nil
}

func (a *Account) Status(ctx context.Context) (Status, error) {
	r, err := a.snapshot()
	if err != nil {
		return Status{}, err
	}
	if r.Key == "" {
		return Status{Waiting: r.Pending != ""}, nil
	}
	user, err := a.client(r).currentUser(ctx)
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	// An old request must not sign out a newer session or attribute its posts
	// to the user who happened to be signed in when this request completed.
	a.mu.Lock()
	defer a.mu.Unlock()
	current, readErr := a.readLocked()
	if readErr != nil {
		return Status{}, readErr
	}
	if current.Key != r.Key || current.ClientID != r.ClientID {
		return Status{}, errChanged
	}
	a.verified = 0
	if errors.Is(err, errExpired) {
		current.Key, current.Owner = "", 0
		if saveErr := a.saveLocked(current); saveErr != nil {
			return Status{}, saveErr
		}
		return Status{}, errExpired
	}
	if err != nil {
		// A transient failure still leaves an account to sign out of. Keep its
		// identifier separate from a successfully verified current user.
		return Status{Owner: current.Owner, Problem: err.Error()}, nil
	}
	if current.Owner != user.ID {
		current.Owner = user.ID
		if err = a.saveLocked(current); err != nil {
			return Status{}, err
		}
	}
	a.verified = user.ID
	return Status{SignedIn: true, Owner: user.ID, User: &user}, nil
}

func (a *Account) SignOut(ctx context.Context, owner int) error {
	client, err := a.forget(owner)
	if err != nil {
		return err
	}
	if err = client.send(ctx, http.MethodPost, "/user-api-key/revoke", nil, nil, nil); err != nil && !errors.Is(err, errExpired) {
		return errors.New("forum/revoke")
	}
	return nil
}

func (a *Account) forget(owner int) (Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.readLocked()
	if err != nil {
		return Client{}, err
	}
	if r.Key == "" {
		return Client{}, errSignedOut
	}
	if r.Owner != owner {
		return Client{}, errChanged
	}
	client := a.client(r)
	r.Key, r.Owner = "", 0
	if err = a.saveLocked(r); err != nil {
		return Client{}, err
	}
	a.verified = 0
	return client, nil
}

// Pin validation and outgoing credentials to a single snapshot. No subsequent
// account switch can make a pending write use somebody else's API key.
func (a *Account) writer(owner int) (Client, error) {
	if owner <= 0 {
		return Client{}, errChanged
	}
	return a.session(owner)
}

func (a *Account) session(owner int) (Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.verified == 0 {
		return Client{}, errSignedOut
	}
	r, err := a.readLocked()
	if err != nil {
		return Client{}, err
	}
	if r.Key == "" {
		return Client{}, errSignedOut
	}
	if r.Owner != a.verified || (owner != 0 && owner != r.Owner) {
		return Client{}, errChanged
	}
	return a.client(r), nil
}
