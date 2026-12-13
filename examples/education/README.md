# Learn Meshwork by following a page

Read a line as **inputs → action → outputs**. A question mark marks a public input. An exclamation mark marks a public output. An unmarked name connects steps. Two consumers need two places, so use `copy` to share a value.

From the repository root, run one lesson below or the whole collection with `go test -count=1 -v ./examples/education`. Each exercise builds the real CLI, runs it in a fresh temporary directory and checks the result. Paths and generated values vary. Lines labeled `expected error` show a deliberate failure. Only run examples and commands you trust.

Try predicting what will happen before reading the result. The [script guide](../../docs/scripts.md) covers flags and limits.

## Review a page before releasing it

A reviewer needs to see the draft before deciding. Extracting review into a reusable script should preserve that ordering. A component that waited for every input would leave the reviewer staring at an empty screen.

Compare [inline.mesh](inline.mesh) with [book.mesh](book.mesh). The second calls [review.mesh](review.mesh) through `[review]`.

```text
?page -> trim -> draft
draft, ?approval -> [review] -> !preview, !final
```

**Predict** — If you decline, which output can you still see?

```sh
go test -count=1 -v ./examples/education -run '^TestReview$'
```

Both versions show `preview = "Chapter 1"`. Only accepting produces `final`. [automatic.mesh](automatic.mesh) uses the preview to obtain approval from a verifier. It works because only `release` waits for approval.

To make the decision yourself, run `go run ./cmd/meshwork script -trace examples/education/book.mesh "page=  Chapter 1  "`. A typed yes in this exercise checks content only. It establishes no reviewer identity.

## Wait for a reference that arrives tomorrow

A scanner and an editor can finish hours apart. A saved wait lets the scanner process exit and preserves its completed work until the editor supplies the missing reference.

In [reconcile.mesh](reconcile.mesh), only `equal` needs the reference. The exercise starts two separate CLI processes with the same private state directory.

**Predict** — How many times will `trim` run across both processes?

```sh
go test -count=1 -v ./examples/education -run '^TestWait$'
```

The first process commits `trim` and waits. The next commits `equal` and prints `matches = true`. A third attempt cannot reuse the completed job.

To try a mismatch, use a fresh directory name for each pair of commands.

```sh
go run ./cmd/meshwork script -state job42 -trace examples/education/reconcile.mesh "scan=  Chapter 1  "
go run ./cmd/meshwork script -state job42 -trace examples/education/reconcile.mesh "reference=Chapter 2"
```

The state directory holds the page text. Keep it private. This checkpoint covers an explicit wait. A crash during a command still requires reconciliation.

## Recover from a temporary lookup failure

A flaky index should not force the scanner to process a page twice. Retrying only the failed lookup preserves completed work and limits how long a persistent failure can hold up the job.

[retry.mesh](retry.mesh) trims a title before calling a [stand-in for an index](lookup/main.go). The first lookup fails in every fresh workspace. The lesson builds the stand-in there and selects the second step by its name from `-plan`.

**Predict** — Does `-retry /script/steps/s2=2` allow two tries or two extra tries?

```sh
go test -count=1 -v ./examples/education -run '^TestRetry$'
```

The trace shows one trim, an unavailable index, then `retry /script/steps/s2 attempt 2 in 100ms`. The second lookup returns `Chapter 1`. The count includes the first attempt.

Remove the retry flag in [the exercise](retry_test.go) to see the failure surface immediately. Choose a retry only if repeating the operation is safe. A timeout could mean a payment was accepted and its reply was lost.

## Check a stream of scanned pages

A scanner keeps producing pages. Reusing one runtime avoids launching a process for every page. Requiring a complete pair per record prevents a missing reference from shifting all subsequent comparisons.

The [three records](pages.ndjson) use the same [reconciliation script](reconcile.mesh) as the wait lesson. Run it with `-stream` and compare the last character of the second scan with its reference.

**Predict** — Does a mismatch stop the third page from being checked?

```sh
go test -count=1 -v ./examples/education -run '^TestStream$'
```

The first run prints `true`, `false`, `true` in order. A mismatch is a valid result. The exercise then drops a required field from record 2. Only record 1 produces output before the error. EOF ends the stream.

To feed your own records in PowerShell, try `Get-Content examples/education/pages.ndjson | go run ./cmd/meshwork script -stream examples/education/reconcile.mesh`. In a POSIX shell, use `go run ./cmd/meshwork script -stream examples/education/reconcile.mesh < examples/education/pages.ndjson`.

## Sign one specific review

Two publication jobs may contain identical text. Signing the page alone would let someone reuse that approval for the other job. Binding the signature to the run and plan preserves the scope of the editor’s decision.

This exercise reuses [book.mesh](book.mesh) unchanged. It creates a temporary editor key, starts two saved reviews and signs only the first request. It uses ML-DSA-65 on Go 1.27+ and explicitly chooses Ed25519 on older toolchains.

**Predict** — Both previews say `Chapter 1`. Which job can use the proof?

```sh
go test -count=1 -v ./examples/education -run '^TestSignedReview$'
```

The second job rejects it and emits no final text. The first accepts it and prints `final = "Chapter 1"`. Its preview was already delivered before the wait.

The lesson supplies `yes` to a disposable signer for repeatability. In [a real review](../../docs/scripts.md#require-a-signature-for-a-saved-review), enroll the editor’s public key independently. The editor should inspect the preview, run and plan on a separate machine and keep the private key there. The signature proves possession of the enrolled key. It cannot establish who controlled that key by itself.

## Undo a staged file after a failed check

Restoring graph state cannot remove a file a command already wrote. A recorded receipt gives a later failure a way to clean up that specific effect, even after a saved wait.

[stage.mesh](stage.mesh) saves a page, then waits for a reference. [undo.json](undo.json) names the step and its undo command. The [helper](staging/main.go) works in a private temporary directory and checks the recorded text before removing the file.

**Predict** — Will the file survive the wait, a mismatch and a successful comparison?

```sh
go test -count=1 -v ./examples/education -run '^TestCompensate$'
```

The file survives the wait. A mismatch triggers cleanup. A new run with matching text keeps the file. If you omit the rule, the mismatch leaves a file behind.

For a shared service, return a unique reservation ID and cancel by that ID. Make repeated cancellation safe. A crash between writing a file and recording the receipt can still require manual cleanup.

## Renew a live worker certificate

An editor sending unpublished pages needs to know which worker receives them. The worker also needs to verify who requested the work. Renewing a certificate while the worker runs keeps that trust usable as keys expire.

The test starts a loopback worker and runs [clean.mesh](clean.mesh) with `trim` placed remotely. It creates a temporary certificate authority, two distinct identities and a random worker token. No setup or external service is needed.

**Predict** — Can the worker identity act as the caller? Will the worker need a restart after `cert renew`?

```sh
go test -count=1 -v ./examples/education -run '^TestRenew$'
```

The caller must use the authority identity. The authenticated call returns `Chapter 1` before and after renewal. A fresh handshake observes a different serial number on the same worker. Changing trust roots still requires a restart.

Go 1.27+ runs the default ML-DSA-65 certificate path. Go 1.24–1.26 explicitly use Ed25519 here. Both paths require hybrid exchange. Older toolchains skip this lesson. For real deployments, keep the signing key off both services and [plan renewals and root changes](../../docs/https.md).

## Call a tool installed on another machine

A laptop can use a tool installed on a worker without knowing its path or installing its dependencies. The worker operator decides which programs and arguments are available. The script only needs an operation name.

[uppercase.mesh](uppercase.mesh) contains the whole client script.

```text
?text -> uppercase -> !result
```

The exercise builds a [small text filter](upper/main.go) and writes its absolute path into a private copy of the worker manifest. It uses the same two HTTPS roles and toolchain requirements as the renewal lesson.

**Predict** — Will `$title` expand as a variable? Can this same caller also ask the worker to run `trim`?

```sh
go test -count=1 -v ./examples/education -run '^TestExport$'
```

The worker returns `CHAPTER $TITLE`. The program reads the page on stdin as data. A request for `trim` fails before execution because this worker exports only `uppercase`.

To try a different filter, change the worker’s [manifest](exports.json) and restart the worker. Keep the script unchanged if the contract still holds. [The operator guide](../../docs/command-exports.md) shows the two-terminal version and explains why programs still need OS isolation and resource limits.

## Keep components focused and callers independent

A reusable review component should own one workflow. Its callers should connect through its public ports while keeping names that make sense in their own context.

[aliased-book.mesh](aliased-book.mesh) connects the review component's `draft`, `approval`, `preview`, and `final` ports to the caller's `cleaned`, `approval`, `shown`, and `published` places. The child keeps its vocabulary and the caller keeps its own.

**Predict** — Which names appear in the caller's public boundary? Will [two unrelated pipelines](unrelated.mesh) compile as one component?

```sh
go test -count=1 -v ./examples/education -run '^TestBoundaries$'
```

The plan exposes `page`, `expected`, and `published`. The child's port names do not leak into that boundary. `meshwork script -check` reports two disconnected workflows in the unrelated example and points to the steps that may belong in separate components.

This is a structural check. Meshwork can see connections, interfaces, types, and placement. It cannot decide whether connected operations serve the same business purpose. The [design guide](../../docs/cohesion-and-coupling.md) separates the enforced properties from the review questions.

## Seal a reusable graph

A reusable YAML graph can expose source and sink places while keeping intermediate places and transitions private. This lets a component change its internal workflow without inviting callers to wire themselves into it.

The [cleaning graph](sealed/graph.clean.meshwork.yaml) declares `page` as its input and `cleaned` as its output. Its `draft`, `prepare`, and `finish` identities are private. The [publishing graph](sealed/graph.publish.meshwork.yaml) binds only the two public places.

**Predict** — What happens if the publisher also tries to bind the cleaner's `draft` place?

```sh
go test -count=1 -v ./examples/education -run '^TestSealedGraph$'
```

The valid pair links successfully. The modified publisher is rejected because `/clean/draft` is absent from the sealed boundary. The same contract limits scenario inputs and expectations, runtime `Put` and `Take`, and Go `Library` references.

Omit `boundary` to keep a graph open while migrating an existing workspace. Use open graphs for workspace assembly where shared identity is intentional. Use sealed graphs for components expected to evolve independently.
