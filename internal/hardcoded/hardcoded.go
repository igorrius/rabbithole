// Package hardcoded recognizes values that do not belong into code, by what they look
// like in any language: secrets and addresses. What it says never contains a secret.
package hardcoded

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	secretName  = regexp.MustCompile(`(?i)(password|passwd|secret|api_?key|secret_?key|token|private_?key|credentials?)$`)
	secretValue = regexp.MustCompile(`^(AKIA[0-9A-Z]{16}|gh[pousr]_\w{30,}|github_pat_\w{30,}|glpat-[\w-]{20,}|sk-[\w-]{20,}|xox[abprs]-[\w-]{10,})|-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	placeholder = regexp.MustCompile(`(?i)example|changeme|placeholder|xxx|your|dummy|[<>{}%$ ]|://`)
	knownHosts  = regexp.MustCompile(`(?i)^(localhost|127\.0\.0\.1|0\.0\.0\.0|\[?::1\]?|www\.w3\.org|schemas\..*|json-schema\.org|.*\.?example(\.(com|org|net))?|.*\.(test|invalid|localhost))$`)
)

// Named says what is wrong with a value of that name, or "". A value that is a secret
// by itself is left to Value.
func Named(name, s string) string {
	if secretName.MatchString(name) && len(s) >= 8 && strings.ContainsAny(s, "0123456789") && strings.ContainsAny(strings.ToLower(s), "abcdefghijklmnopqrstuvwxyz") &&
		!placeholder.MatchString(s) && !secretValue.MatchString(s) {
		return "The value of " + name + " looks like a secret. In the history of git it stays for good"
	}
	return ""
}

// Value says what is wrong with a value whatever its name is, or "".
func Value(s string) string {
	if secretValue.MatchString(s) {
		return "This looks like a secret. In the history of git it stays for good"
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" && u.User != nil {
		if pw, has := u.User.Password(); has && pw != "" && !placeholder.MatchString(pw) && !knownHosts.MatchString(u.Hostname()) {
			return "This address has a password in it. In the history of git it stays for good"
		}
	}
	return ""
}

// Address says what is wrong with the address of a service in the middle of the code, or "".
func Address(s string) string {
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") || strings.ContainsAny(s, " \n") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || !strings.Contains(u.Hostname(), ".") || u.User != nil || knownHosts.MatchString(u.Hostname()) {
		return ""
	}
	return "The address of " + u.Hostname() + " is fixed here: another environment cannot have its own"
}
