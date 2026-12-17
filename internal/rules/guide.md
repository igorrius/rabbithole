A rule is JavaScript (an ES module) that exports two functions. It runs in a sandbox without files, network or imports; console.log goes to the log of rule_test.

info() returns {name, description, languages}. languages are those whose functions the rule gets: "go", "ts" for TypeScript and JavaScript; without it only Go. Both are for people: the name of at most 30 characters stands before every finding, such as "Transactions"; the description says in plain words what the agreement is, such as "Repositories take the transaction from the context and never begin one."

check({functions, files}) gets the change and returns the places that break the agreement: [{path, line, text}]. The text is one sentence for the reviewer that names the thing, such as "SaveOrder begins a transaction itself". Return [] if there is nothing.

functions are the new and modified functions, methods and handlers of the change. A large change comes in parts, so judge every function on its own:
- name ("Create"), recv (the type of a method, without *, or ""), pkg (import path), path, line, endLine
- signature (as in the code), change ("added" or "modified"), test (true in _test.go files)
- entries: labels of the entry points this function handles itself, such as "POST /orders"
- code: its source, comments included
- uses: what it mentions, in the order of the code: [{pkg, recv, name, kind, line}]. kind is "func", "method", "type", "var", "const" or "field". Standard library and dependencies are included: {pkg: "time", recv: "", name: "Now", kind: "func", line: 12}. This is resolved by the compiler: prefer it to searching in code.
- language: "go" or "ts". In TypeScript uses are only the functions of the repository it calls, pkg is their directory, and libraries are not there: search the code for them.

files are all changed files, also those that are not Go:
- path, status ("added", "modified", "deleted", "renamed")
- added and deleted: [{line, text}]

Compare pkg with endsWith or includes where a part of the path is enough. Skip tests unless the agreement is about them. Point to the line of the use, not of the function, where there is one. A rule that is not certain should return nothing: too many false findings and nobody reads them.
