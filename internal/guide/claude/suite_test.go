//go:build unix

package claude

import (
	"strings"
	"testing"

	"github.com/igorrius/rabbithole/internal/guide"
	"github.com/igorrius/rabbithole/internal/guide/guidetest"
)

func TestProvider(t *testing.T) {
	t.Setenv("LOG", t.TempDir()+"/log")
	failed := func(text, status string) string {
		return `cat >/dev/null; echo '{"type":"result","is_error":true,"api_error_status":` + status + `,"result":"` + text + `"}'; exit 1`
	}
	answers := map[guidetest.Scenario]string{
		guidetest.Answers:      streamed,
		guidetest.Hangs:        "sleep 60 & wait",
		guidetest.RateLimited:  failed("You have hit your session limit", "429"),
		guidetest.SignedOut:    failed("Not logged in", "null"),
		guidetest.UnknownModel: failed("There is an issue with the selected model", "404"),
	}
	guidetest.Run(t, func(t *testing.T, s guidetest.Scenario) guidetest.Subject {
		account := signedIn
		if s == guidetest.SignedOut {
			account = strings.Replace(signedIn, "true", "false", 1)
		}
		p := fake(t, "if [ \"$1\" != -p ]; then\n"+account+"\nexit; fi\n"+answers[s])
		return guidetest.Subject{Provider: p, Access: guide.Access{Method: MethodCurrent, Secret: token}}
	})
}
