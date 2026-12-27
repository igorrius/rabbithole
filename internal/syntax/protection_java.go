package syntax

import "regexp"

// The ways of Spring, Jakarta EE and Bean Validation.
var javaGuards = &bracesGuards{
	protects: regexp.MustCompile(`^(check|verify|validate|ensure|authori[sz]e|authenticate|sanitize|escape|assert)(d|r|s)?([A-Z_0-9]\w*)?$|^require([A-Z_0-9]\w*)?$` +
		`|^(has(Any)?(Permission|Role|Access|Authority|Scope)\w*|is(Admin|Allowed|Authori[sz]ed|Granted|Authenticated|Permitted)|authenticated|fullyAuthenticated|denyAll|requiresSecure|tryConsume|acquirePermission)$`),
	ignores:      of("checkNotModified"),
	asserts:      regexp.MustCompile(`^(Assert|Preconditions|Validate)\.\w+$|^MessageDigest\.isEqual$`),
	guards:       regexp.MustCompile(`^(PreAuthorize|PostAuthorize|PreFilter|PostFilter|Secured|RolesAllowed|DenyAll|Authenticated|Requires(Permissions?|Roles?|Authentication|User)|HasPermission|Valid|Validated|RateLimit\w*|CircuitBreaker|Bulkhead|CsrfProtection|Lock|Version)$`),
	rules:        regexp.MustCompile(`^(NotNull|NotBlank|NotEmpty|Size|Min|Max|Positive\w*|Negative\w*|Pattern|Email|Digits|Past\w*|Future\w*|DecimalM(in|ax)|Length|Range|AssertTrue|AssertFalse|URL|UUID)$`),
	ruled:        "validation.constraints",
	transactions: regexp.MustCompile(`^Transactional$`),
	begins:       regexp.MustCompile(`(?i)(^|\.|new )transaction(Template|Operations|Manager)(\(\))?\.(execute\w*|getTransaction)$|\.beginTransaction$|\.setAutoCommit$`),
	locks:        regexp.MustCompile(`(?i)(lock|mutex|sem(aphore)?)(\(\))?\.(lock|lockInterruptibly|tryLock|acquire\w*|tryAcquire)$`),
	quits:        of("System.exit", "response.sendError", "resp.sendError"),
	loops:        regexp.MustCompile(`^(ParameterizedTest|RepeatedTest|TestFactory|\w+Source)$`),
	checks:       regexp.MustCompile(`^((\w+\.)?(assert\w*|verify\w*|fail)|(\w+\.)?then|.*\.(andExpect|expectNext\w*|expectError\w*|verifyComplete|expectStatus|expectBody))$`),
	refuses:      regexp.MustCompile(`^orElseThrow$`),
	closes:       []string{"close", "release", "unlock", "shutdown", "shutdownNow"},
}
