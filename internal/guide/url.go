package guide

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// ParseURL checks the address of a provider and writes it in one way, without a
// slash at the end. The key goes to this address, so it has to be HTTPS, except
// on this computer. Errors do not repeat the address: it may contain a secret.
func ParseURL(address string) (string, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http"):
		return "", errors.New("this is not an address such as https://api.example.com/v1")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return "", errors.New("the address must not contain a user, a password, a query or a fragment")
	case u.Scheme == "http" && !thisComputer(u.Hostname()):
		return "", errors.New("an address outside this computer must begin with https://")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// OnThisComputer reports whether an address of ParseURL leads to this computer.
func OnThisComputer(address string) bool {
	u, err := url.Parse(address)
	return err == nil && thisComputer(u.Hostname())
}

func thisComputer(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// modelName is strict because the name may become an argument of a command.
var modelName = regexp.MustCompile(`^[A-Za-z0-9~][A-Za-z0-9~._:/@\[\]-]{0,127}$`)

// ValidModel reports whether id can be the name of a model.
func ValidModel(id string) bool { return modelName.MatchString(id) }
