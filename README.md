<img src="web/public/icon.svg" alt="" width="96" height="96">

# rabbithole

[![Latest release](https://img.shields.io/github/v/release/igorrius/rabbithole)](https://github.com/igorrius/rabbithole/releases/latest)
[![License: Apache 2.0](https://img.shields.io/github/license/igorrius/rabbithole)](LICENSE)

**Review changes by following the code, not the list of files.** Go in depth; TypeScript, Python, PHP, Rust, Java and C# too.

AI writes code faster than people can understand it, and a merge request shows only the changed lines: no beginning, no end, no *why*. rabbithole opens a change from your repository in an IDE-like view in the browser and starts where the program does. Pick an HTTP route, a command or a test, and follow the calls down to what changed.

It does not hand you a verdict. It helps **you understand and control the code**.

![Routes to the change on the left, the function of a call opened inside the diff, a note of the guide at the line, and the overview of the change on the right](docs/images/review.png)

## Quick start

On Linux or macOS (x86-64 and ARM64):

```sh
curl -fsSL https://raw.githubusercontent.com/igorrius/rabbithole/main/install.sh | sh
```

Then, in any git repository:

```sh
cd ~/projects/my-service
rabbithole
```

Your current branch opens in the browser, compared with the default branch of the remote. Changes you have not committed are in the review, too, so you can look at what an AI has just written before you commit it. If there is nothing to compare, name what you want to see, such as `rabbithole my-branch`, or `rabbithole HEAD~3..HEAD` for the last three commits.

You need `git`. Go code is analyzed with the `go` on your `PATH`; for the [other languages](#other-languages) press **Install** under **Programming languages** in the settings of the right panel, once for each. No account, root access or configuration is needed, and the [AI guide](#the-guide) is optional.

## What you get

- **[Routes](#routes) to the change.** A tree from entry points (HTTP, gRPC, Kafka, cobra commands, `main`, tests) that shows only the calls leading to changed code.
- **[Flow](#flow).** The route you are on as a diagram, with the conditions of the calls.
- **[Context in place](#reading-the-code).** Open a function inside the diff, right where it is called. Go to definition, find usages, and step back along the path you took.
- **[Modules](#entry-point-modules).** Is a library hidden behind a wrapper of your team? The guide writes a module that finds its entry points, and you turn it on.
- **[An AI guide](#the-guide), if you want one.** What the change does, whether it does what the task asks, where to look with your own eyes, and answers to your questions, with links into the code. It can also [look closer](#the-guide) at one subject, such as security or concurrency. It explains and points out; the decision stays yours.
- **[Your choice of AI](#ai-providers).** Claude, OpenRouter, Gemini, Grok Build, Codex, GitHub Copilot, or any API like that of OpenAI, also a model on your own computer. Claude and Grok Build have been used with real accounts, the others are experimental.
- **[Comments and a report](#comments-and-the-report).** Leave questions, remarks, blockers and notes on lines, then take them away as Markdown, as you wrote them or translated.
- **[Merge and pull requests](#merge-and-pull-requests) by link,** of GitLab and GitHub, with the discussions of your colleagues next to the code. Send the comments you choose there.
- **Progress.** Mark changes as reviewed and see what is left. After a restart the review opens where you stopped, and [new commits](#new-commits) keep your place.
- **[In VS Code](#in-vs-code) too.** The same review in a tab of the editor, one key away from the code.
- **Local and read-only.** One binary, served on `127.0.0.1` behind a one-time token. It never modifies your repository, and publishes nothing but the comments you choose and confirm.

## Usage

```
rabbithole                          # HEAD and what is not committed vs the default remote branch (origin/HEAD)
rabbithole --uncommitted            # only what is not committed
rabbithole feature/x                # all of a branch vs the default branch
rabbithole main..feature/x          # changes on feature/x since it left main, as in a merge request
rabbithole origin/main..origin/x    # remote branches; fetched first
rabbithole HEAD~3..HEAD             # the last three commits
rabbithole 1a2b3c4                  # a single commit
rabbithole https://gitlab.example.com/team/shop/-/merge_requests/42
rabbithole https://github.com/team/shop/pull/42
rabbithole init                     # set up the AI guide: choose a provider and sign in
rabbithole init --provider codex    # add another one
rabbithole probe codex              # check that its program only reads code (grok, codex, copilot)
rabbithole init gitlab <address>    # let rabbithole work with your merge requests
rabbithole init github              # the same for pull requests, if GitHub CLI is not signed in
rabbithole update                   # install the latest release
```

Flags: `--no-open`, `--no-fetch`, `--no-analysis`, `--reindex`, `--port N`, `--repo PATH`, `--base BRANCH` (for links), `--attached` (for editors: stop when standard input is closed), `--version`.

### Merge and pull requests

Give rabbithole the link of a merge request of GitLab, on any domain, or of a pull request of GitHub. It finds your clone: in the current folder, or anywhere if you have reviewed that project before. The commits are fetched with the access your git already has, also those of a pull request from a fork. No branch is created or switched, and your files stay as they are. New commits are followed.

Git does not know the target branch. For a public project GitLab or GitHub tells it; for a private one rabbithole needs a token that can read. Without it the review is against the default branch, with a note, unless you name another with `--base`.

- **GitLab:** run `rabbithole init gitlab <address>` once and enter a token with the scope `api`. That one token is for everything: reading, and sending what you confirm. With `read_api` only reading works.
- **GitHub:** if [GitHub CLI](https://cli.github.com) is signed in, there is nothing to do: its token is used when github.com does not answer without one, and is not saved. Otherwise run `rabbithole init github` once and enter a token that can read and write pull requests. For GitHub Enterprise: `rabbithole init github <address>`.

The title and the description then become the task of the review, too. A token you enter is kept in `credentials.json`, readable only by you, and is sent to that server only, over https. rabbithole writes with it only what you send, reply or resolve yourself.

**What others have written there** is in the review, too, so you do not repeat it. An open discussion is one folded line under its line of code, marked with **GitLab** or **GitHub**; click it to read it with the replies. The **Comments** panel lists all of them: general ones, those whose line is gone, and, folded, the resolved ones. They follow their lines after new commits, are never part of your report. GitLab gives discussions only with a token, even for a public project; without one GitHub does not tell which ones are resolved. With `--no-fetch` they are not asked for.

**Is it fixed?** **Check what is fixed** in the same place lets the guide compare the open discussions with the code as it is now: fixed, partly, not fixed, or the code is gone, and why. It only proposes; **Resolve** and **Reopen** are your clicks, and change the discussion in the merge request for everybody. **Reply** writes there, too. The texts of your colleagues go to the AI only when you press that button. A comment you have sent has **Resolve** as well: it is settled here and resolved there. When somebody else resolves it or opens it again, your comment follows.

**Sending your comments.** The **Report** tab has **Send to shop!42…** when the review was opened by a link. It shows word by word what would be written, in the language the report is shown in; choose the comments and confirm. Nothing is sent before that. Each one goes to its line with its kind in front (**Blocker:** …); one whose line is not in the diff becomes a general comment with a link to the place. A line that begins with a command of GitLab, such as `/close`, goes there as text and does nothing, in replies too. Notes are not chosen at first, as they may be for yourself. What was sent has a link to it and is not sent again.

**Editing what you have sent.** A comment you edit afterwards says **sent, edited since**. **Update in GitLab…** on it, or the same **Send to shop!42…** window, shows what the merge request says now and the new text, and replaces the one with the other when you confirm. The discussion, its replies and its place stay. If the comment has been changed on the website after you looked, nothing is overwritten: open the window again to see how it is now.

Sending, replying and resolving need a token that may write. If yours can only read, run `rabbithole init gitlab <address>` again: the new token replaces it.

On GitLab every comment on a line is a thread that can be resolved, and so are general blockers and questions; general remarks and notes are plain comments.

A request that is merged already is compared with its target branch as it was before the merge.

## Reviewing

### Routes

The left panel starts at entry points (`net/http`, chi and `map[string]handler` route tables, gRPC methods, Kafka consumers of Sarama, cobra commands, `main`, tests, exported functions nobody calls) and shows only the calls that lead to the change: `●` changed, `✓` reviewed, `↑` already shown above. `no route` means no entry point was found for a change. If a library is wrapped so that the handler is not visible where it is registered, the panel says so and offers to find it with the guide. The path you took stays above the editor. In the code, lines that register a route and the functions that serve one are marked; a click on the mark shows the route in the panel.

### Behavior

A diff shows other lines, the **Behavior** tab shows what entry points do differently: `POST /orders` now also `writes audit_log`, or no longer `sends messages to orders.created`. rabbithole follows the calls from each entry point in both versions and compares where they leave the program: tables in SQL, HTTP and gRPC calls, messages, Redis, files, other programs, mail and environment variables. A click leads to the place, with the entry point above it. Entry points with the same difference are told once.

The code before the change is analyzed for it in the background, once everything else is ready, and saved like the other index. Calls into libraries are not followed: one that rabbithole does not know is named itself, such as `calls rates.Desk.Ask`. "Nothing else than before" is about what the code reads, writes and calls; what it does with the data may still be different.

### Input

"`in` has been validated somewhere" is easily believed in a review. The **Input** tab shows it: which values a request brings, which SQL they end in, and what compares them on the way. `name` of `POST /projects` goes through `Service.Create` and `Repo.Insert` to `writes projects`, and `len(in.Name) > 100` in `project.go:41` looks at it. Every step and every check is a link. Only values whose way leads through the changed lines are listed, those that nothing checks first.

It works in six languages, from the handlers that the modules for entry points find:

- **Go**: `net/http` and chi, gRPC, gin, echo, fiber and Connect; SQL of `database/sql`, pgx, sqlx, gorm, squirrel and interfaces shaped like them.
- **TypeScript and JavaScript**: Express and Fastify, and handlers of Koa, Hono and React Router if a module of yours finds them; SQL of pg, mysql2, better-sqlite3 and what is called like them, Prisma, Drizzle, Kysely, Knex, and `` sql`…` ``, whose values are no part of the text. What zod and other validators look at counts as checked.
- **PHP**: Laravel and Symfony; SQL of Eloquent and the query builder, PDO, mysqli and Doctrine. The rules of `validate()` and of form requests are shown as checks, and `integer`, `date` and the like as types.
- **Python**: FastAPI, Flask and Django, with handlers written as functions or as classes (Flask-RESTful, Flask-RESTX, flask-smorest, `MethodView`, class-based views, Django REST framework); SQL of the DB-API and psycopg, SQLAlchemy, the Django ORM and Peewee. Limits of Pydantic fields count as checks, and so do Django forms, serializers and the types and choices of a `RequestParser`.
- **Java**: Spring and JAX-RS; SQL of JDBC, `JdbcTemplate`, JPA and Hibernate, Spring Data and MyBatis annotations. Bean Validation counts where `@Valid` asks for it. Queries in XML files are not read.
- **C#**: ASP.NET Core with controllers and `app.MapGet`; SQL of ADO.NET, Dapper and Entity Framework, also through MediatR. Annotations of data and FluentValidation are shown as checks.

Go is followed with the types the compiler knows. The others are read as they are written, with the calls their language servers find, so a value that goes through a function of a library rabbithole does not know is lost there: a way that is shown is there, but some may be missing. Where more than four classes could answer a call, as with a bus of commands, none is followed.

Fields of structures and objects are told apart. A number, a date or a UUID counts as checked by its type, and a comparison with an empty value is named as no more than that. What the server has put into the context itself is not input. Values are not followed through global variables, queues, caches or what is read back from the database, and whether a check is the right one is for you to say.

### What to read next

The button **Next** beside the path of your dive, or `G`, leads through the whole change: to changed code that is called from the function at the cursor, then back to what you have left out on the way, then on to the next function of **Start here**. Rest the mouse on it to see where it leads and why.

`8 left` beside it counts the changed functions you have not opened yet. A click lists them: first those called from here, with the line of the call, then the others. Those you have never opened are named above the report too, before you take it away. Being opened is not being reviewed: those marks are only yours to set. After new commits or edits only the functions whose own code has changed count as not opened again.

### Flow

![Flow of POST /orders: boxes for functions, arrows for calls with their conditions](docs/images/flow.png)

**Flow**, the tab below the editor, draws the route you are on: from the entry point to the change, with the conditions of calls on the arrows, such as `if err != nil` or `defer`. It follows the cursor; a click on a box or an arrow leads to the code. Press `F` or **Open large** to see it next to the files, with the whole editor area: the same picture, zoom with Ctrl+wheel, drag to move. A quiet `⇢` at the end of a line says that the line is on a way to the change; a click shows its place in Flow, and `Alt+←` or `Esc` leads back to the code.

### Reading the code

Unchanged functions and types a change uses can be opened in place, and everything works inside them too. Rest the mouse on a name to see what it is, where it lives and, for an alias, what it stands for. Hold `Ctrl/Cmd` over it to see its comment and code as well; click to go there.

Types and functions of libraries are explained with their documentation, and their definition opens the source of the library, read-only and in a color of its own. Routes and Flow stay in your code.

A call through an interface leads to the interface first. To see what runs behind it, press `I` on the name, or click it and choose **Implementations**: the only one opens at once, several are listed, production code before tests. The interface itself says it too, at the end of its line: `implemented by memory.Store` or `3 implementations`; a click goes there. In Go the type checker decides, so names alone never count, and types of libraries your code has values of are listed as well, such as `*http.Client` behind an interface of your own. Other languages ask their language server; there the notes stand beside interfaces that code of the repository calls.

A click on a name highlights it everywhere in the file, with marks beside the scrollbar; only the same variable, constant or function counts, not the same text. Hold `H` to squeeze the file to the lines that have it, also those the diff does not show, with two lines around each. Release it and the code is back as it was, or click a line to go there.

Press `W`, or **Whole** at the top right of the file, to read a file as it is now: from the first line to the last, with new lines marked and deleted ones left out. Comments, markers and navigation work there as in the diff. The tab says `whole` then. Each file remembers its own view, and the next one opens as a diff, so that no deletion is overlooked.

Files you only look at leave no tab behind: one in italics closes when you go on. It stays after a comment, a mark or a question to the guide, until the whole file is reviewed. A file you find with `Ctrl/Cmd+P` or **+** opens in a tab of its own beside the others, and so does a definition you open with `Ctrl/Cmd+Shift`+click, or a usage picked with `Ctrl/Cmd` held: the file you came from stays open. A file you come back to opens where you were in it.

A new function that looks like an existing one gets a note under its signature, such as `≈ looks like money.Format`. They are compared by structure, literals and names, not by the names of variables. The guide compares the code of such pairs when it writes the overview.

### Start here

While no file is open, rabbithole suggests where to begin: the changed functions in the order in which they deserve attention, each with the reasons, such as `used in 14 other places · no test reaches it · touches money`. A click takes you there along the route from its entry point, so `Alt+←` leads back up. The **Start here** tab below keeps the list at hand, with a button for the next function that is not reviewed yet.

Rules make the order, not a model: how much has changed, how many branches there are, who uses it outside of the change, whether tests reach it, its markers, and sensitive subjects such as money, access rights, stored data or cryptography. It is an order to read in, not a verdict.

Below the list are files that were **usually changed together** with those of the change, but not this time. They come from the last 1000 changes of the base branch, where a merged branch counts as one: a file is named if it was there in at least 70% of them.

### Markers

Some things are easily overlooked in a diff, most of all in code written by AI. rabbithole points to them with a quiet line under the code, such as `⚑ Resources resp.Body is never closed`, and lists them all in the **Markers** tab below. They appear by themselves once the code is indexed; **⚑** in the header says how many there are and opens the list, and files that have some are flagged in the tree:

| Kind | What it points to |
|---|---|
| Contract | A changed function that promises something else, with the places outside the change that still use it as before: another signature, parameters in another order, a new `nil` or `panic`, an error that is gone. Also changed names in JSON and other formats. |
| Gone | Protection the change has taken away, shown where it was: a check that ended a function with an error, a lock, a deferred cleanup, a time limit, recovery from a panic, checks of tests and whole tests. It is silent when the same may have moved elsewhere in the change. |
| Neighbors | New code that leaves out a step nearly all similar code around it takes, such as `33 of 37 other handlers of changes under /v1/orders call actorFrom, this one does not`, with the places to compare. Handlers are compared within one part of the API, methods within one type, and what reads is kept apart from what changes something. A step is told once, even when several such groups take it. |
| Input | What a request brings and nothing on the way looks at: a value that becomes a part of the SQL text and is not compared with what is allowed, or any text that is written to the database. IDs and other values that only choose a row are left out. |
| Errors | Errors that are thrown away, replaced by `nil` or skipped, and a swallowed panic. A comment on the line or above it counts as an explanation. |
| Resources | Answers, rows and files that are never closed, a context that is never cancelled, HTTP clients and servers without a timeout. |
| Concurrency | Goroutines that write to one variable without a lock or never end, `defer` inside a loop, a new context where the one of the caller is at hand. |
| Dead and extra | New code that nothing uses, or only tests, branches that can never run, an interface with one implementation next to it. |
| Tests | Changed logic that no test reaches, not even through other code, tests that check nothing or are always skipped. |
| Hardcoded | Secrets, addresses, limits and durations in the middle of the code. The text of a marker never shows the secret. |

TypeScript and JavaScript have the same kinds, with what goes wrong there:

| Kind | What it points to |
|---|---|
| Contract | Also a function that returns a promise now while old calls use the result without `await`, one that can now return `null` or `undefined`, or that throws now. A new optional parameter and a wider type are no news. |
| Gone | Checks that ended a function, `try`/`catch` and `.catch`, `finally`, time limits, assertions and whole tests. |
| Errors | Empty `catch` and `.catch(() => {})`, a failure replaced by an ordinary value, a promise nothing waits for, `@ts-ignore` without a reason. |
| Concurrency | `async` functions given to `forEach`, `filter` or `useEffect`, which do not wait for them. |
| Resources | `useEffect` that starts something and never undoes it, `createObjectURL` without `revokeObjectURL`. |
| Dead and extra | New declarations whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. |
| Tests | `.only` that leaves out all other tests, skipped tests, tests that check nothing. |
| Hardcoded | Secrets and addresses. |

PHP has them too, with the ways of Laravel, Symfony and WordPress:

| Kind | What it points to |
|---|---|
| Contract | Another signature, a new `null` or `false` in the result, a new `throw` or `exit`. A new parameter with a default and a wider type are no news, and types added to old code are none either. |
| Gone | Checks that ended a function or a request, also `abort_if` and `?? throw`; `authorize`, `can`, nonces and escaping; `middleware('auth')` of a route or a group, `#[IsGranted]`, a request class with rules; transactions and `lockForUpdate`; `catch`, `finally`, time limits, assertions and whole tests of PHPUnit and Pest. |
| Errors | An empty `catch`, a failure replaced by an ordinary value, `@` before a call whose result nobody looks at, `@phpstan-ignore` without a reason, and `Exception` in a namespace without `\` or `use`: such a `catch` never catches anything. |
| Resources | cURL and Guzzle without a timeout, a transaction that nothing rolls back. |
| Dead and extra | `dd()` and `var_dump()` left over, new functions, private methods and plain classes whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. |
| Tests | Tests that check nothing, `assertTrue(true)` included, skipped tests without a reason, `->only()`. |
| Hardcoded | Secrets, also as the default of `env()`, and addresses. |

Blade templates are read as well. **Gone** notices a form that has lost its `@csrf`, content that is still there without the `@can`, `@auth`, `@role` or `@if($user->can(…))` around it, and a value that was escaped with `{{ }}` and is shown with `{!! !!}` now. The other rules look at the code in `@php` and `{{ }}`, and `@dd` or `@dump` left over is dead and extra code.

Python has them with the ways of Django, FastAPI and Flask:

| Kind | What it points to |
|---|---|
| Contract | Another signature, also a parameter renamed while old calls give it by its name, a function that is `async` now and is called without `await`, a new `None` in the result, a new `raise` or `sys.exit`. A new parameter with a default and types added to old code are no news. |
| Gone | Checks that ended a function, `assert` in code included; decorators such as `@login_required`, `Depends(…)`, permission classes, mixins and middleware; `has_perm` and the like, `raise_for_status()`, `yaml.safe_load`; transactions, `select_for_update` and locks; `except`, `finally`, time limits, assertions and whole tests of pytest and unittest. |
| Errors | `except` that forgets the error, a failure replaced by an ordinary value, a bare `except`, `suppress(Exception)`, `return` in `finally`, results of `gather(return_exceptions=True)` nobody looks at, `raise NotImplemented`, `# type: ignore` without a reason. |
| Concurrency | Blocking calls such as `time.sleep` and `requests` in `async` functions, a task of `create_task` that nothing keeps, a default value such as `[]` that the function changes, so that all calls share it. |
| Resources | Requests, `urlopen` and SMTP without a timeout, a file that is never closed, a lock that stays locked after an error. |
| Dead and extra | `breakpoint()` left over, new functions, constants, private methods and plain classes whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. |
| Tests | Tests that check nothing, `assert (x, "text")`, which is always true, `mock.called_once()` instead of `assert_called_once()`, `raises(Exception)`, skipped tests without a reason. |
| Hardcoded | Secrets and addresses. |

Java has them with the ways of Spring, Jakarta EE and JUnit:

| Kind | What it points to |
|---|---|
| Contract | Another signature, a new `null` in the result, a new `throw` or `System.exit`, a function that returns a `Mono` or `Flux` now while old calls never subscribe to it. A wider type and a new overload are no news. |
| Gone | Checks that ended a function, `orElseThrow` included; annotations such as `@PreAuthorize`, `@RolesAllowed`, `@Valid` and `@NotBlank`; calls like `checkAccess`, `hasRole` and `authenticated()`; `@Transactional`, `synchronized` and locks; `catch`, `finally`, time limits, assertions and whole tests of JUnit and TestNG. |
| Errors | An empty `catch`, a failure replaced by an ordinary value, `printStackTrace()` alone, a new error that does not name its cause, `return` in `finally`, a task given to `submit` whose error nobody sees, `@Transactional` on a private method, where Spring ignores it. |
| Concurrency | `InterruptedException` that is caught and forgotten, `wait()` outside of a loop, blocking calls in functions that return a `Mono` or `Flux`, a static `SimpleDateFormat`. |
| Resources | Files, connections and executors that are never closed, HTTP clients and sockets without a timeout, a lock that stays locked after an error. |
| Dead and extra | New private methods and plain classes whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. |
| Tests | Tests that check nothing, `assertThat(x)` alone, `assertThrows(Exception.class, …)`, skipped tests without a reason. |
| Hardcoded | Secrets, also as a default value, and addresses. |

C# has them with the ways of ASP.NET Core, Entity Framework, xUnit, NUnit and MSTest:

| Kind | What it points to |
|---|---|
| Contract | Another signature, also a parameter renamed while old calls give it by its name, a new `null` in the result, a new `throw`, a function that returns a `Task` now while old calls do not wait for it. A wider type, a new parameter with a default and a new overload are no news. |
| Gone | Checks that ended a function, `?? throw` included; attributes such as `[Authorize]`, `[ValidateAntiForgeryToken]` and `[Required]`; calls like `ThrowIfNull`, `IsInRole` and `UseAuthorization`; transactions, `lock` and semaphores; `catch`, `finally`, `using`, time limits, assertions and whole tests. |
| Errors | An empty `catch`, a failure replaced by an ordinary value, `throw e`, which forgets where the error comes from, a new error that does not name its cause, `async void` outside of event handlers, a task that nothing waits for. |
| Concurrency | `.Result`, `.Wait()` and `Thread.Sleep` in `async` functions, `async` functions given to `ForEach`, `Parallel.For` or `StartNew`, which do not wait for them, a static `Random`. |
| Resources | Files and connections that are never closed, a new `HttpClient` in a `using`, a lock that stays locked after an error. |
| Dead and extra | `Debugger.Break()` left over, new private methods and plain classes whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. |
| Tests | Tests that check nothing, `ThrowsAny<Exception>`, a check of an `async` function without `await`, skipped tests without a reason. |
| Hardcoded | Secrets, also as a default value, and addresses. |

Rust has them with the ways of tokio, axum, Actix Web, Rocket, sqlx and Diesel. What the compiler finds by itself is left to it:

| Kind | What it points to |
|---|---|
| Contract | Another number of parameters, parameters of one type that have changed places, a function that is `async` now while old calls do not await it, a new `panic!`, `assert!` or `process::exit`. |
| Gone | Checks that ended a function, `ensure!`, `let … else` and `ok_or(…)?` included; attributes such as `#[has_role]`, `#[validate]` and `#[serde(skip_serializing)]`; extractors such as `AuthUser`, `Claims` and `Valid`; layers for sign-in and limits; transactions, `for_update` and locks; `error_for_status()`, handled errors, time limits, assertions and whole tests. |
| Errors | `Err(_) => {}`, a failure replaced by `Ok(())` or an empty value, `let _ =` before `commit()` or `write_all()`, `map_err(\|_\| …)` that forgets the cause, `unwrap()` on the network or a file in a function that returns a `Result`, a spawned task whose error nobody sees, `todo!()`, `unsafe` without a `// SAFETY:` comment, a future that nothing awaits. |
| Concurrency | `std::thread::sleep` and `reqwest::blocking` in `async` functions, a lock of `std` held over an `.await`, `static mut`, `unsafe impl Send` without a reason. |
| Resources | `reqwest` without a timeout. |
| Dead and extra | `dbg!()` left over, new functions, types and `pub` methods whose name is nowhere else in the repository, conditions that are always the same, code after a `return`. In a package for crates.io, what is `pub` is left out. |
| Tests | Tests that check nothing, `matches!(…)` without `assert!`, `#[should_panic]` that any panic satisfies, `#[ignore]` without a reason. |
| Hardcoded | Secrets, also as a default value, and addresses. |

Next to the code, rabbithole looks at what is often the riskiest part of a change. These need no code analysis:

| Kind | What it points to |
|---|---|
| Migrations | In `.sql` files of a directory such as `migrations`: dropped and renamed tables and columns, `NOT NULL` without a default, uniqueness that old rows may not have, changes of every row, locks of whole tables (PostgreSQL), and a change of a migration that exists already. What a migration makes itself, or undoes on the way back, is left out. |
| Dependencies | New direct dependencies, other major versions, steps back, `replace`, and a newer Go in `go.mod`; also `dependencies` in `package.json`. |
| Settings | Environment variables that new Go code reads and no other file of the repository mentions, if the repository writes such variables down at all. |

Rules find them, not a model: they are there as soon as the code is analyzed, cost nothing and are the same every time. Only lines of the change are marked, and generated code is left out. Dead code, missing tests and neighbors need the whole call graph, so they are left out too when a part of the code does not compile on your computer; the tab says so. A rule can be wrong, so look at the code before you decide:

- **Ask** lets the guide read the code and say whether it is a real problem. It never runs by itself.
- **Comment** makes the marker your comment.
- **Dismiss** removes it until the code around it changes. Dismissed ones are at the end of the tab.

The buttons above the list turn kinds off and on, for all reviews.

### Rules of your own

Every team has agreements no general tool knows: the time comes from a clock, a repository never begins a transaction itself, every consumer checks for repeated messages. **Rules of your own…** in the **Markers** tab turns one into a rule: choose **Write with the guide** and say it in plain words. The guide looks at how your code keeps the agreement now, writes the rule, and tries it. You see what it finds in this change and how often it would speak up in the whole code, and turn it on, or not.

From then on the rule runs in every review, without the guide and without cost, and its findings are markers like the others, with a button of their own to hide them. Have the guide change a rule, go back to the version before, or edit the code yourself: it is a small JavaScript program in the same sandbox as [modules](#entry-point-modules), without files or network. Rules are kept for you in the application directory, never in the repository.

### Files

**All files**, above the list of files, switches from the changed ones to the whole project at the commit under review, read-only. Folders with changes have a dot, and navigation works in every file of an analyzed language. `Ctrl/Cmd+P`, `Shift` twice, or **+** beside the tabs, finds any file too, the changed ones first, and functions, types and methods by their name, or a part of it, once the analysis is done: a declaration of exactly that name comes right after a file of that name, tests come last.

Paste a place there to go straight to it: `/home/me/shop/svc/create.go:42` from an editor, a line of a stack trace, or a link to a file on GitHub or GitLab with `#L42`. The folder of the repository may be another one, as on the computer of a colleague. The line is taken as it is, in the commit under review.

Drag the borders between panels to resize them; double-click a border to reset it. The sizes are kept for the next run.

### In VS Code

The extension opens the review in a tab of the editor instead of the browser. With the program installed:

```sh
curl -fsSLO https://github.com/igorrius/rabbithole/releases/latest/download/rabbithole-vscode.vsix && code --install-extension rabbithole-vscode.vsix
```

Press the button in the title of Source Control, or run **rabbithole: Review This Branch**. `O` or `F4` in the review opens the line in the editor, `Ctrl/Cmd+Alt+U` in the editor shows its line in the review, also when your working copy has other changes. [More about the extension](vscode/README.md).

It is new and has been tried on Linux only. It is not in the Marketplace yet, so it does not update itself: run the command again.

### Comments and the report

![Comments at the lines and the report below](docs/images/report.png)

Press `C` on a line, or click `+` beside it, and choose what it is: a question, a remark, a blocker or a note. **Comments** lists them all. **Report** makes one Markdown text of them, to copy whole or comment by comment, or to download. rabbithole sends it nowhere.

The report opens in the language from the settings, and everything you copy is in it; **As written** shows the original. What is not translated yet is translated by the fast model when you press Translate or copy it, leaving code as it is. Translations are kept, so only new or edited comments are translated again.

### Uncommitted changes

Started without a range, rabbithole reviews your branch together with everything in the working copy that is not committed: staged and unstaged changes, deleted and new files. The top of the page then says **+ uncommitted**. `rabbithole --uncommitted` leaves out the commits of the branch and shows only what is on top of the last one. A range, a branch or a commit you name shows commits only.

- Files ignored by git are not in the review. New files over 5 MB are left out, and if there are more than 2000 new files, all of them are, because then a folder such as `node_modules` is missing in `.gitignore`; the page says so. Files you have staged are always in.
- The files may change while you review. A few seconds after the last change the page says **Your files have changed**, and shows them when you press **Show**.
- When you commit, comments, reviewed marks and your place stay, because it is the same review.
- Nothing is written to your repository, not even to its index: rabbithole keeps what it needs in its own cache directory, for 30 days.

### New commits

rabbithole follows the branch while you review. Commits in the repository are noticed within seconds, pushed ones within a minute if the range names a remote branch (not with `--no-fetch`). The new version is prepared in the background, and the code on the screen stays until you press **Show**. Then your place with the way that led there, comments, reviewed marks and threads are kept, and comments move with their lines. A reviewed mark goes only when the code of that change has become another one, not when it has moved.

A comment you are still writing stays while you scroll, open other files or start another comment, and is there again after **Show**, or after you have closed the review and opened it later, in VS Code too. The tab of its file stays open. Only when it could not be kept, because rabbithole has stopped, does the browser ask before you close the tab. A question to the guide is not kept: send or clear it first.

A comment also follows its function when that is moved within the file or to another one, which a diff shows as deleted here and added there. It then says **moved from** and the old file. This works for discussions of a merge request, too, and in all languages, without a language server. The function has to keep its name and at least half of its lines, and there must be only one such place.

A function that was renamed keeps its comments as well, in the same place or in another one, and they say **renamed from** and the old name. Since only the code can tell that it is the same function, more of it has to be the same: at least 60 % of the lines of both versions, four or more of them, and no other function may be nearly as similar. When it is not certain, the comment stays where it was, as **the line has changed**.

### Keys

Press `?` or `F1` in the review to see them. Letters work on any keyboard layout.

| Key | Action |
|---|---|
| `G` | Next changed function: deeper from here, or what is left |
| `D`, `Ctrl/Cmd+B`, `F12` or `Ctrl/Cmd`+click | Go to definition |
| `Ctrl/Cmd+Shift`+click | Go to definition in a new tab beside the file you are in |
| `U` or `Shift+F12` | Find usages; type to filter the list. `Ctrl/Cmd` with a click or `Enter` opens one in a new tab |
| `I` or `Ctrl/Cmd+Alt+B` | Go to what implements an interface or its method |
| `Alt+←` or `Esc` | One level up |
| `Alt+→` | Forward again |
| `Ctrl/Cmd+P`, `Shift` twice or **+** beside the tabs | Go to a file, function or type by its name, a pasted path with a line, or a link, in a tab of its own |
| `L` or the crosshair at the top right | Show the open file among **All files** |
| `O` or `F4` | Open the line in the editor, [in VS Code](#in-vs-code) |
| `S` | Find a route by method, path, topic or a function on the way |
| `F` | Show the code at the cursor in Flow, and back |
| Hold `H`, or click **Same name** at the top right | Show only the lines with the highlighted name; a click goes there |
| `N` / `P` or `F7` / `Shift+F7` | Next / previous change |
| `W` or **Whole** at the top right | The whole file as it is now, without deleted lines, and back |
| `C` or `+` in the gutter | Comment on the line |
| `Ctrl/Cmd+Enter` / `Esc` | Save / cancel the comment |
| `R` | Mark the change at the cursor reviewed, or the nearest one |
| `Shift+R` or **Mark file reviewed** | Mark the whole file reviewed and open the next one that is not. A click on the mark in the file list only marks it |
| `E` | Explain the code at the cursor |
| `A` | Ask the guide about the code at the cursor |
| `Alt+↑` / `Alt+↓` | Highlight more / less code around it |
| Middle click on a tab | Close the file |
| Double click on a tab, or on a file in the list | Keep the tab open |

## The guide

The right panel explains the change in your language. Set it up once with `rabbithole init`: it asks for the [AI provider](#ai-providers) and then for the way to sign in. Then choose the models in the settings of the panel: a thorough one for the overview, such as Opus, and a fast one for explanations and questions, such as Haiku. They may come from different providers. Tick **Use for new reviews** to keep the choice for other reviews too; it is ticked and grey when they use it already.

![A question about a picked piece of code and the answer in the right panel](docs/images/ask.png)

- **This change** is prepared when you open a review for the first time. As long as the code stays the same it is never made again by itself, also after an update of rabbithole or a change of the model; a button offers a new one. After new commits the guide brings it up to date: it reads only what is new, drops the notes that are settled, and keeps the others at their lines.
- **Names are links.** Functions, types, flags and errors marked as code in an answer lead to their declarations. The code analysis resolves them, not the model, starting from the code the answer is about.
- **Look here.** With the overview come a few notes at the lines worth checking with your own eyes, marked ⚠ in the routes and files, and with a triangle beside the scrollbar of an open file, so you see where to scroll. Security comes first and is checked in every overview; then correctness, compatibility, and simplicity. Turn one into your comment, edited as you like, or dismiss it. Nothing of them gets into the report by itself. A dismissed note stays away after new commits, also when the guide would say it in other words, until the code at its line changes; **Dismissed** lists them, and brings one back.
- **The code at the cursor** is explained when you ask for it with `E`. Explanations are kept, so seeing one again costs nothing.
- **Ask where the code is.** Click a name: rabbithole highlights the whole piece of code it belongs to, such as `app.Service`, with **Ask**, **Definition** and **Usages** beside it (a name in its own declaration has no **Definition**; an interface and its methods also have **Implementations**). `Alt+↑` takes in more: the call, the statement, the function. A selection grows to whole pieces too, so the guide always knows exactly what you mean. `A` asks about the code at the cursor. It also works in blocks opened inside the diff.
- **The task.** Paste what the change was supposed to do, for example from Jira. The guide then knows the purpose, and **Compare with the change** goes through the requirements one by one: done, partly, missing, with the places, and what the change does beyond the task.
- **Look closer.** Besides the overview the guide can go into one subject: security, concurrency, errors and failures, performance, tests, or one of your own, written in plain words, such as "every consumer takes the same message twice". It runs only when you click it, knows the notes you have already, and puts its own at their lines under its name. The result is kept; after new commits it stays, and **Check new commits** looks only at the difference.
- **What is fixed.** After new commits your comments move with their lines, and the thorough model compares the open ones with the new code, by itself and once for every version you open. It proposes fixed, partly fixed, not fixed, or that the code is gone, and says where it has seen that; the **Comments** tab shows how many wait for you. You confirm, in the list or at the line: settled comments are folded and stay out of the report.
- **Questions about the change** go into the field at the bottom of the panel. The guide knows where you are and how you got there.
- **Threads.** Every explanation and every question is a thread of its own, and you can reply in it. Collapse it, or mark it as read: it moves to the archive at the bottom, from where you can open it again or return it. Threads are kept with the review.

<table>
<tr>
<td width="50%"><img src="docs/images/guide-task.png" alt="The task compared with the change, one requirement after another: done, partly, missing"></td>
<td width="50%"><img src="docs/images/guide-look.png" alt="Look closer: security, concurrency, errors, performance, tests, and a subject of your own"></td>
</tr>
<tr>
<td align="center">The task, compared with the change</td>
<td align="center">A closer look at one subject, here one of your own</td>
</tr>
</table>

### AI providers

| Provider | Set up with | Needs | State |
|---|---|---|---|
| [Claude](https://code.claude.com) | `rabbithole init --provider claude` | Claude Code and your subscription | in daily use |
| [OpenRouter](https://openrouter.ai) | `rabbithole init --provider openrouter` | an account, paid for by use | experimental |
| [Gemini](https://ai.google.dev) | `rabbithole init --provider gemini` | a key of the Gemini API, paid for by use; Google has a free tier | experimental |
| Any API like that of OpenAI | `rabbithole init --provider api` | an address, and a key if the server wants one | experimental |
| [Grok Build](https://x.ai/cli), once Cursor | `rabbithole init --provider grok` | the `grok` command, and its account or a key of the xAI API | works with a real account |
| [Codex](https://developers.openai.com/codex/cli) | `rabbithole init --provider codex` | the `codex` command, and a ChatGPT subscription or a key of the OpenAI API | experimental |
| [GitHub Copilot](https://github.com/github/copilot-cli) | `rabbithole init --provider copilot` | the `copilot` command and a plan of Copilot | experimental |

**Experimental** means that a provider has tests, but few people have used it, or nobody yet with a real account: that is so for Gemini, Codex and GitHub Copilot. `init` and the settings say so too. Please [tell](https://github.com/igorrius/rabbithole/issues) what does not work.

`rabbithole init` without flags asks for everything. Run it again to add a provider; the models you use stay until you choose others. Tokens and keys are kept in `credentials.json`, readable only by you.

- **Claude.** Use a separate token or the account Claude Code is signed in to.
- **OpenRouter** has models of many companies. Sign in through the browser, which creates a separate key for rabbithole, or paste a key you have. Only models that can use tools are offered. Under each new answer you see what it has cost. By default your code goes only to services that keep no data; turn that off in the settings to choose from more models.
- **Gemini.** Create a key in [Google AI Studio](https://aistudio.google.com/api-keys) and paste it. **Mind the free tier:** if the project of the key has no billing, [Google may use what you send](https://ai.google.dev/gemini-api/terms), your code included, to improve its products, and people may read it. With billing it does not, nor for users in the EEA, Switzerland and the United Kingdom. Google does not tell rabbithole what an answer costs. A subscription of Google AI or Antigravity cannot be used: the `agy` command has no documented way to run without its own tools and your settings, and Google does not allow other programs to use its sign-in.
- **Any API like that of OpenAI**: OpenAI itself, [Ollama](https://ollama.com), LM Studio, the gateway of your company. Give its address, such as `https://api.openai.com/v1` or `http://localhost:11434/v1`, and a name of your choice. You can have several. Only a server on this computer may be reached without `https://`. The models come from the server if it lists them; otherwise type the name. Not every model can use tools, and one that cannot sees no code, so rabbithole tries that as soon as you choose a model from the list. In a script, pass everything: `rabbithole init --provider api --auth none --url http://localhost:11434/v1 --name Ollama`. To remove such a connection, delete it from `config.json`, in the same directory as `credentials.json`.
- **A model on your computer** needs no internet, and your code goes nowhere. It needs room for the code it reads: Ollama starts with as little as 4K tokens on many computers and drops what does not fit without a word, so start it with more, for example `OLLAMA_CONTEXT_LENGTH=64000 ollama serve`.
- **Grok Build.** An external sign-in command from its `config.toml` is not supported.
- **Codex.** If it keeps its sign-in in the keyring of the system, rabbithole cannot use it: take a key.
- **GitHub Copilot.** Use the account `copilot` is signed in to, or a fine-grained token with the permission Copilot Requests. Without an account of its own the command uses that of GitHub CLI. An organization can turn the command off, or forbid MCP servers, without which the model sees no code; rabbithole tells you when it meets that.

The settings of the right panel show the providers you have connected, with a green dot beside those that work and the command that helps beside those that do not. The commands that connect others are under **Connect a provider**. A few letters find a model among hundreds, by its name or provider; the list tells the price for a million tokens, input / output, and how much the model can keep in mind, where the provider says so, and begins with those you chose lately. **Check** asks the chosen model for one word, so you know that it answers. **Check again** loads the lists anew.

While the AI works, the provider and the model are named beside what it is doing, such as "Reading the code… · Grok Build · grok-5": the overview and the questions may go to different ones.

### What the model can reach

The model reads the code only through rabbithole, which gives it nothing but read access. Claude Code runs in an empty directory, without its own tools, hooks or other MCP servers. Grok Build runs the same way, with an empty home directory, and is stopped if it offers the model anything else; it also sends the beginning of a question to xAI once more, for a title. Codex has an empty home directory too, and no environment in which it could open files or run programs. GitHub Copilot has an empty home directory, with nothing of yours but who is signed in, and a session without its own tools; rabbithole looks at the list of tools before it sends a question. Models of OpenRouter, Gemini and other APIs have no other tools at all. The code it looks at is sent to the provider. Everything else in rabbithole works without the guide, and nothing is sent until you set it up and choose a model.

Grok Build, Codex and GitHub Copilot are programs with a terminal and files of their own, and a later version of one may change how it is kept from them. `rabbithole probe grok`, `codex` or `copilot` checks the version you have: a script in place of the model tries to reach the terminal, files and your MCP servers, then a model of your account gets two short questions. Nothing is changed. The report has no keys, names or code. Please post it, above all if you have an account: [Grok Build](https://github.com/igorrius/rabbithole/issues/128), [Codex](https://github.com/igorrius/rabbithole/issues/129), [GitHub Copilot](https://github.com/igorrius/rabbithole/issues/130).

## Entry point modules

![The list of modules, with what each one has found](docs/images/modules.png)

Entry points are found by modules, one for each kind. **Modules** above the routes, or a click on a tag such as `grpc`, opens the list: what each one has found in this review, what it looks for, and a switch. Choices apply to all reviews.

If a library is unknown, or your team hides it behind a wrapper, choose **Write with the guide**. It looks at how handlers are registered in your code, writes a module, tries it, and shows what it finds. You turn it on, have it changed, or go back to the version before. It works together with the built-in module for the library, and what both find is there once. Routes shows only entry points that lead to the change; the window lists the others too. Modules are JavaScript in a WebAssembly sandbox without files or network; they are kept for you in the application directory, never in the repository, and work in later reviews without the guide.

## Code analysis

The analysis runs in the background; the diff is usable right away. It takes a few seconds, also on the first run: 7–8 s on services of 130–190 thousand lines. It type-checks a temporary copy of the head commit and never runs the code. Missing modules are downloaded first, with your own Go settings, as `go build` would do. The code index is saved, so the next launch on the same code is ready almost at once.

Code behind a custom build tag is left out, as in a plain `go build`, so its changes show up as `no route`. Pass the tag the usual way: `GOFLAGS=-tags=mytag rabbithole …`.

If some packages do not compile, routes are built from what could be resolved and a banner names the packages. Calls through interfaces are resolved to the implementations that actually get there; when that cannot be determined, every implementation in the repository is offered.

Dependencies come from your Go module cache, or are downloaded by your own `go` with your settings, private modules included. If one cannot be downloaded, the banner says why. Usually it is enough to run `go mod download` in the repository and to start rabbithole again; a private module needs its host in `GOPRIVATE` and git access without a password prompt.

### Other languages

**TypeScript and JavaScript** get navigation, calls and routes, through the language server of TypeScript 7 (`tsc`). rabbithole takes it from your `PATH` if it is version 7 or newer, never from the repository, and not the script for Node.js that `npm install` puts there; otherwise **Install** in the settings of the guide, under **Programming languages**, downloads the pinned version from npm, checks it, and keeps it in the directory of rabbithole. Routes start at pages of React Router (`<Route>` elements and `createBrowserRouter`), at HTTP routes of Express and Fastify, at tests of Vitest and Jest by their names, and at the code of files such as `main.tsx`, and lead through components (`<OrderForm/>`), calls and implementations of interfaces. Requests with `fetch` and axios and the storage of the browser are effects. [Markers](#markers) point to what is easily overlooked, as in Go. The server gets a copy of the commit and nothing of your environment; libraries come from `node_modules` of your working copy if its lock file is the same as in the commit. If they are not installed, the banner above the routes says what to run. Calls it cannot follow, such as those of untyped values, are counted and named. The index is saved, so the next launch on the same code is ready in about a second. **Behavior** compares what pages and routes request in both versions. A rule of your team gets functions of TypeScript when its `info()` says `languages: ["ts"]`; their `uses` are the functions of the repository they call.

**Python** works the same way through the language server of [ty](https://docs.astral.sh/ty/) 1.5 from Astral, found in your `PATH` or installed from its GitHub release on request. Routes start at FastAPI, Flask and Django routes, at tests of pytest and at code of modules such as `if __name__ == "__main__"`. Requests with requests and httpx are effects, and a marker points to a coroutine nobody awaits. Libraries come from `.venv` of your working copy if its lock file (`uv.lock`, `poetry.lock`, `requirements.txt` and others) is the same as in the commit. Implementations of a `Protocol` are not known to ty, so such calls end there.

A class that handles requests in Python has a route for each method it has or inherits: `get` and `post` of Flask-RESTful, `MethodView` and Django, the actions of a view set and its `@action` methods, and what a class-based view of Django calls, such as `form_valid`, `get_queryset` and `perform_create`. The object routes are registered on may be made in another file (`from .ext import api`), also by a class of your own that only adds something to the one of the library. Paths are shown in full: with the prefixes of `include(…)` in Django, of blueprints (`url_prefix`), `Api` and namespaces in Flask, and of `include_router(…)` and `mount(…)` in FastAPI, also when they are set in another file. A route that is reachable at several addresses is shown at each of them. A path or prefix may also be a constant, such as `PREFIX = "/api"` or `f"{PREFIX}/orders"`, if its file gives that name a value only once. A part that is only known when the application runs, such as `prefix=settings.API`, is shown as `…`. Views that are registered by code of their own, for example in a loop, are not found.

**PHP** works the same way through [PHPantom](https://github.com/PHPantom-dev/phpantom_lsp) 1.1, a language server that needs no PHP, found in your `PATH` or installed from its GitHub release on request. Routes start at `Route::get(…)` and `Route::resource(…)` of Laravel, with the prefixes, namespaces and controllers of their groups and with controllers written as `'Orders@show'`; a part of a path that is only known when the application runs is shown as `…`, and routes whose path or controller is a variable are left out. They also start at `#[Route]` of Symfony, tests of PHPUnit and code of files such as `public/index.php`. PHPantom runs tools of a project such as PHPStan only in workspaces trusted in its own global settings; rabbithole gives it a home of its own where nothing is trusted, and turns these tools off besides. Libraries come from `vendor` of your working copy if `composer.lock` is the same as in the commit. If `vendor` holds other versions than `composer.lock` asks for, the banner says so: calls through types of libraries, such as models of Laravel, are followed well only after `composer install`. Of the calls that could not be followed, only those that may lead to code of the repository are counted; functions of PHP itself are not among them.

**Rust** works the same way through [rust-analyzer](https://rust-analyzer.github.io), found in your `PATH` or installed from its GitHub release on request; the one of rustup is not used, because it asks the project which toolchain to run. Routes start at `main` and at functions marked as tests, such as `#[test]` and `#[tokio::test]`, and at HTTP routes of axum, Actix Web and Rocket. Paths are shown in full: with the prefixes of `scope(…)` and `configure(…)` in Actix Web, `nest(…)` in axum and `mount(…)` in Rocket, also when the router is made in another file or crate of the repository. A route that is reachable at several addresses is shown at each of them, and a part of a path that is only known when the application runs is shown as `…`. Calls within macros such as `assert_eq!(save(1), 2)` are followed, and a call of a trait's method leads to its implementations. Cargo, build scripts and procedural macros can run any code, so none of them is started: rabbithole describes the project to rust-analyzer from `Cargo.toml` and `Cargo.lock` itself. What such scripts and macros generate is therefore not seen, and code for another platform, such as `#[cfg(target_arch = "wasm32")]`, is not followed. Libraries come from what Cargo has already downloaded (`~/.cargo/registry`), and the standard library from `rustup component add rust-src`; if something is missing, the banner says so.

**Java** works the same way through [java-analyzer](https://github.com/l0ng-ai/java-analyzer), a young language server that needs no JVM, found in your `PATH` or installed from its GitHub release on request. Routes start at `main`, at tests of JUnit and TestNG, and at HTTP routes of Spring (`@GetMapping` and the like, with the path of the class) and JAX-RS; a call of an interface's method leads to its implementations. Maven and Gradle run what a project tells them to, so neither is started. The server reads `pom.xml` itself and takes libraries that Maven has already downloaded (`~/.m2/repository`). Of a Gradle project the directories with sources are known, but not its libraries, so calls through their types are not followed. The types of Java itself come from the newest JDK on your computer; it is read, not run.

**C#** works the same way through the [language server of Microsoft](https://github.com/dotnet/roslyn), installed from NuGet on request (67 MB). It is a program of .NET itself, so it needs the .NET SDK 10 or newer on your computer. Routes start at the code of `Program.cs` and at `Main`, at tests of xUnit, NUnit and MSTest, and at HTTP routes of ASP.NET Core: `[HttpGet]` and the like with the `[Route]` of the controller, and `app.MapGet(…)` with its groups; a call of an interface's method leads to its implementations. Project files can run any code, so .NET never sees them: rabbithole reads `.csproj`, `Directory.Build.props` and `Directory.Packages.props` as plain text, takes projects, packages and shared sources from them, and gives the server project files of its own that run nothing. Conditions in them are not evaluated, and what source generators and Razor pages produce is not seen. Libraries come from what NuGet has already downloaded (`~/.nuget/packages`); if something is missing, the banner says so. C# is still experimental: it has been tried on examples, not on a large real repository.

If the program for a language is not installed, its files are read by their syntax alone. You get colors, the changed functions and classes in their own part of the routes panel, **Start here** by size and branches, similar code, picking whole pieces of code, and a guide that knows what has changed. What names stand for is not known then, so there is no navigation and no routes, and only TypeScript, JavaScript, PHP, Python, Java, C# and Rust have those [markers](#markers) that need the syntax alone, and rabbithole says so instead of guessing.

One review can have several languages at once. How much is known of each is shown under **Programming languages**. All of this is new: please [report](https://github.com/igorrius/rabbithole/issues) what looks wrong.

## Install, update, uninstall

The install script puts the latest [release](https://github.com/igorrius/rabbithole/releases) into `~/.local/bin` after checking its SHA-256 checksum. It does not edit your shell configuration; if `~/.local/bin` is not in your `PATH`, it prints the line to add.

To install elsewhere or pin a release, set variables for `sh`:

```sh
curl -fsSL https://raw.githubusercontent.com/igorrius/rabbithole/main/install.sh | RABBITHOLE_INSTALL_DIR=~/bin RABBITHOLE_VERSION=v0.1.0 sh
```

To update:

```sh
rabbithole update           # install the latest release
rabbithole update --check   # only report whether there is one
```

An open review tells you about a new release too. **Update** does the same as the command, then starts rabbithole again at the same address: the page loads itself again, with your comments, conversations and place. An answer the guide is writing at that moment is stopped. If you press Later, you are not told about that release again in this tab.

For this, rabbithole asks GitHub for the number of the latest release, at most every six hours while a page is open, and sends nothing about you or your code. To ask now, press **↻** next to the version at the top: it tells you that the version is the latest, or offers the newer one. To turn the check off, put `"noUpdateCheck": true` into `config.json` in the application directory (see below); **↻** and `rabbithole update` still work.

To uninstall, delete `~/.local/bin/rabbithole`. Reviews and settings are kept in `~/.config/rabbithole` on Linux and `~/Library/Application Support/rabbithole` on macOS (or in `$RABBITHOLE_HOME` if it is set); delete that folder too if you do not need them. Versions up to 0.6 kept reviews in `~/.cache/rabbithole` or `~/Library/Caches/rabbithole`; they are taken over on the first run and the old files stay.

## Status and plans

rabbithole is young: expect rough edges, and please [report them](https://github.com/igorrius/rabbithole/issues). It knows Go best; see [other languages](#other-languages) for the rest.

Next: settings kept in a repository. See the [milestones](https://github.com/igorrius/rabbithole/milestones) and the [design document](docs/superpowers/specs/2026-12-15-rabbithole-design.md) (in Ukrainian).

## Development

Building from source requires Go 1.27+, Node 20+ and `git`.

```
make build                      # bin/rabbithole, a single binary with the UI embedded
make test                       # Go and frontend tests
go test -tags e2e ./cmd/...     # end-to-end: builds the binary and drives it over HTTP
make vscode                     # bin/rabbithole-vscode.vsix, the extension
make dist VERSION=v0.2.0        # release archives in bin/dist
```

To publish a release, push a version tag that points at a commit on `main`. The `Release` workflow waits for that commit's CI, then builds and publishes it:

```sh
git tag v0.2.0 origin/main && git push origin v0.2.0
```

Found a vulnerability? See [SECURITY.md](SECURITY.md).

## License

Apache License 2.0, see [LICENSE](LICENSE).

rabbithole is not affiliated with, endorsed or sponsored by GitLab Inc. or GitHub, Inc. GITLAB is a trademark of GitLab Inc. in the United States and other countries and regions. GITHUB is a trademark of GitHub, Inc.
