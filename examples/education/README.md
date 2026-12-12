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
