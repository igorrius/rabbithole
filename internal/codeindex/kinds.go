package codeindex

import "github.com/igorrius/rabbithole/internal/analyzer"

// Kinds of markers, the same for all languages: one switches them on and off once. What
// a language finds of a kind is its own business.
var (
	GoneKind = analyzer.MarkerKind{ID: "gone", Name: "Gone",
		About: "Protection the change has taken away: checks, locks, cleanup, time limits, and what tests made sure of. The marker stands where it was."}
	ErrorsKind = analyzer.MarkerKind{ID: "errors", Name: "Errors",
		About: "Errors that are thrown away, replaced by an empty result or skipped, a panic that is swallowed, a promise nothing waits for. A comment on the line or above it counts as an explanation."}
	ResourcesKind = analyzer.MarkerKind{ID: "resources", Name: "Resources",
		About: "Answers, rows and files that are never closed, a context that is never cancelled, HTTP clients and servers without a timeout, effects of components that are never undone."}
	ConcurrencyKind = analyzer.MarkerKind{ID: "concurrency", Name: "Concurrency",
		About: "Goroutines that write to the same variable without a lock or never end, defer inside a loop, work that ignores the context of its caller, async functions given to code that does not wait for them, calls that hold up all other async work, and default values that all calls share."}
	UnusedKind = analyzer.MarkerKind{ID: "unused", Name: "Dead and extra",
		About: "New code that nothing uses, or only tests, branches that can never run, and an interface with one implementation."}
	TestsKind = analyzer.MarkerKind{ID: "tests", Name: "Tests",
		About: "Changed logic that no test reaches, tests that check nothing, tests that are always skipped, and one that keeps the others from running."}
	HardcodedKind = analyzer.MarkerKind{ID: "hardcode", Name: "Hardcoded",
		About: "Secrets, addresses, limits and durations in the middle of the code that belong into settings or deserve a name. Secrets are never shown here."}
)
