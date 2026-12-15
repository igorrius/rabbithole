package config

import (
	"path/filepath"
)

const credentialsFile = "credentials.json"

type credentials struct {
	Version int               `json:"version"`
	Secrets map[string]string `json:"secrets"` // by SecretName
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

// SecretName is what the secret of a provider is saved under. With another
// address it is another name, so a key is never sent where it does not belong.
func SecretName(provider, url string) string {
	if url == "" {
		return provider
	}
	return provider + " " + url
}

// LoadSecret returns a saved secret, or "".
func LoadSecret(dir, name string) (string, error) {
	c, err := loadCredentials(dir)
	return c.Secrets[name], err
}

// SaveSecret stores a secret readable by the user only; an empty one is removed.
func SaveSecret(dir, name, value string) error {
	return locked(dir, func() error {
		c, err := loadCredentials(dir)
		if err != nil {
			return err
		}
		if value == "" {
			delete(c.Secrets, name)
		} else {
			c.Secrets[name] = value
		}
		return writeJSON(filepath.Join(dir, credentialsFile), c, 0o600)
	})
}
