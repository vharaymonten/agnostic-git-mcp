package oauthx

import (
	"errors"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/zalando/go-keyring"
)

// ErrNoToken means the store holds no token for a key: nobody has signed in yet.
var ErrNoToken = errors.New("no stored token")

// KeyringStore keeps tokens in the operating system's credential store: the macOS Keychain,
// Windows Credential Manager or the Linux Secret Service.
type KeyringStore struct{ service string }

// NewKeyringStore returns a store that files its entries under service.
func NewKeyringStore(service string) *KeyringStore { return &KeyringStore{service: service} }

// Get returns the token stored under key, or ErrNoToken.
func (s *KeyringStore) Get(key string) (string, error) {
	tok, err := keyring.Get(s.service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNoToken
	}
	if err != nil {
		return "", errorx.E(err, errorx.CodeConfig, errorx.Message("cannot read the sign-in from the system keychain"))
	}
	return tok, nil
}

// Set stores token under key, replacing any earlier one.
func (s *KeyringStore) Set(key, token string) error {
	if err := keyring.Set(s.service, key, token); err != nil {
		return errorx.E(err, errorx.CodeConfig, errorx.Message("cannot save the sign-in to the system keychain"))
	}
	return nil
}

// Delete removes the token stored under key, or returns ErrNoToken.
func (s *KeyringStore) Delete(key string) error {
	err := keyring.Delete(s.service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrNoToken
	}
	if err != nil {
		return errorx.E(err, errorx.CodeConfig, errorx.Message("cannot remove the sign-in from the system keychain"))
	}
	return nil
}
