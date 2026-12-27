package syntax

import "regexp"

// The ways of ASP.NET Core, Entity Framework and DataAnnotations.
var csharpGuards = &bracesGuards{
	protects: regexp.MustCompile(`^(Check|Verify|Validate|Ensure|Authori[sz]e|Authenticate|Sanitize|Escape|Assert|Demand)(d|r|s)?([A-Z_0-9]\w*)?$|^(Require|ThrowIf)([A-Z_0-9]\w*)?$` +
		`|^(Has(Any)?(Permission|Role|Access|Claim|Scope)\w*|Is(InRole|Admin|Allowed|Authori[sz]ed|Granted|Permitted)|(Html|Url|JavaScript)Encode|FixedTimeEquals|` +
		`Use(Authentication|Authorization|HttpsRedirection|Hsts|RateLimiter|Antiforgery))$`),
	ignores:      of("ThrowIfCancellationRequested"),
	asserts:      regexp.MustCompile(`^Guard\.|^(Debug|Trace)\.Assert$|^Contract\.Requires$`),
	guards:       regexp.MustCompile(`^(\w*Authorize|Authorize\w+|(Auto)?Validate\w*|RequireHttps|RequiredScope\w*|EnableRateLimiting|RequestSizeLimit|HasPermission|RequiresPermission|ServiceFilter|ConcurrencyCheck|Timestamp|BindNever|JsonIgnore)$`),
	rules:        regexp.MustCompile(`^(Required|StringLength|MaxLength|MinLength|Length|Range|RegularExpression|EmailAddress|Compare|Url|Phone|CreditCard|AllowedValues|DeniedValues|FileExtensions)$`),
	ruled:        "DataAnnotations",
	transactions: regexp.MustCompile(`^(Transactional|Transaction|UnitOfWork)$`),
	begins:       regexp.MustCompile(`\.BeginTransaction(Async)?$|^new TransactionScope$`),
	locks:        regexp.MustCompile(`^Monitor\.(Try)?Enter$|(?i)(sem\w*|mutex|lock|gate)(\(\))?\.(Wait(Async|One)?|LockAsync)$|\.Enter(Read|Write|UpgradeableRead)Lock$`),
	quits:        of("Environment.Exit", "Environment.FailFast"),
	loops:        regexp.MustCompile(`^(Theory|TestCase\w*|InlineData|MemberData|ClassData|DataRow|DynamicData|Repeat|Values\w*)$`),
	checks:       regexp.MustCompile(`^\w*Assert\.\w+$|\.(Should\w*|Verify\w*|Received\w*|DidNotReceive\w*)$|^(Verify|Expect)$`),
	refuses:      noSilencer,
	closes:       []string{"Dispose", "DisposeAsync", "Close", "Release"},
	attributes:   true,
}
