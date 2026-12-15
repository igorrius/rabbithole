package config

import (
	"path/filepath"
)

const credentialsFile = "credentials.json"

type credentials struct {
	Version int               `json:"version"`
	Secrets map[string]string `json:"secrets"` // by provider
}

func loadCredentials(dir string) (credentials, error) {
	c := credentials{Version: version}
	if err := readJSON(filepath.Join(dir, credentialsFile), &c, &c.Version); err != nil {
		return credentials{}, err
	}
	if c.Secrets == nil {
		c.Secrets = map[string]string{}
	}
	return c, nil
}

// LoadSecret returns the saved secret of a provider, or "".
func LoadSecret(dir, provider string) (string, error) {
	c, err := loadCredentials(dir)
	return c.Secrets[provider], err
}

// SaveSecret stores the secret of a provider readable by the user only; an empty one is removed.
func SaveSecret(dir, provider, value string) error {
	return locked(dir, func() error {
		c, err := loadCredentials(dir)
		if err != nil {
			return err
		}
		if value == "" {
			delete(c.Secrets, provider)
		} else {
			c.Secrets[provider] = value
		}
		return writeJSON(filepath.Join(dir, credentialsFile), c, 0o600)
	})
}
