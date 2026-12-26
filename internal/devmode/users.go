// Package devmode holds features that exist only with --dev: the dev users
// file, dev sign-in and (later) seed data and the notification sink.
package devmode

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"go.yaml.in/yaml/v3"
)

// User is a dev identity from the dev users file. Its tg_id need not be a
// real Telegram account; dev sign-in trusts it because --dev is loopback-only.
type User struct {
	TgID        int64  `yaml:"tg_id" json:"tg_id"`
	DisplayName string `yaml:"display_name" json:"display_name"`
	Username    string `yaml:"username" json:"username,omitempty"`
	Language    string `yaml:"language" json:"language"`
}

// Users is the ordered list from the file.
type Users []User

// Find returns the user with the given Telegram id.
func (us Users) Find(tgID int64) (User, bool) {
	i := slices.IndexFunc(us, func(u User) bool { return u.TgID == tgID })
	if i < 0 {
		return User{}, false
	}
	return us[i], true
}

// LoadUsers reads and validates a dev users file:
//
//	users:
//	  - tg_id: 100001
//	    display_name: Anna
//	    username: anna   # optional
//	    language: ru     # ru or en
func LoadUsers(path string) (Users, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied path, dev mode only
	if err != nil {
		return nil, fmt.Errorf("read dev users file: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var doc struct {
		Users Users `yaml:"users"`
	}
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse dev users file %s: %w", path, err)
	}
	if err := doc.Users.validate(); err != nil {
		return nil, fmt.Errorf("dev users file %s: %w", path, err)
	}
	return doc.Users, nil
}

func (us Users) validate() error {
	var errs []error
	seen := map[int64]bool{}
	for i, u := range us {
		switch {
		case u.TgID <= 0:
			errs = append(errs, fmt.Errorf("users[%d]: tg_id must be positive", i))
		case seen[u.TgID]:
			errs = append(errs, fmt.Errorf("users[%d]: duplicate tg_id %d", i, u.TgID))
		}
		seen[u.TgID] = true
		if u.DisplayName == "" {
			errs = append(errs, fmt.Errorf("users[%d]: display_name is required", i))
		}
		if u.Language != "ru" && u.Language != "en" {
			errs = append(errs, fmt.Errorf("users[%d]: language must be ru or en", i))
		}
	}
	return errors.Join(errs...)
}
