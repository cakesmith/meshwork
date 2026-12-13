# Educational scripts

The educational layer tests one proposition:

> A Meshwork script is a tool with named openings. You can run it, connect another tool to an opening, or leave that opening for someone else.

It is an experimental front end to the canonical Meshwork graph and runtime. It is small enough to learn in one sitting and strict enough to expose data dependencies, fan-out, waiting, failure, composition, and placement.

## The first lesson

```text
?text -> trim -> !result
```

Every line reads as:

```text
what it takes -> what does the work -> what it makes
```

There are four pieces of syntax:

| Syntax | Meaning |
| --- | --- |
| `?` | Public input |
| `!` | Public output |
| `->` | Direction of information |
| `,` | More than one value |

Build or run directly from the repository:

```sh
go build -o meshwork.exe ./cmd/meshwork
./meshwork.exe script ./examples/education/clean.mesh "text=  hello  "
```

With one public Text input and no `name=value` argument, the command reads stdin. With one public Text output, it writes the unwrapped text to stdout.

## Explicit fan-out and parallel work

One place contains at most one immutable typed token. One consumer receives the right to consume it. Use `copy` when two independent steps need the same Text value:

```text
?source -> copy -> left, right
left -> trim -> first
right -> trim -> second
first, second -> equal -> !same
```

The educational compiler rejects a private name with two consumers. Independent ready operations start in the same execution wave. The script describes dependencies instead of an execution order.

The CLI's built-in catalog is deliberately small:

| Operation | Contract | Purpose |
| --- | --- | --- |
| `trim` | Text → Text | Normalize CRLF and trim outer whitespace |
| `copy` | Text → Text, Text | Explicit immutable fan-out |
| `equal` | Text, Text → Bool | Compare typed token hashes |
| `verify` | Text, Text → Approval | Approve equal content |
| `release` | Text, Approval → Text | Release the exact approved content |

The public `script` package accepts a caller-supplied catalog. These operations are teaching examples, not a universal application library.

## Local commands with no wrapper

A JSON argument vector in brackets is a trusted local Text-to-Text operation:

```text
?text -> ["tr","a-z","A-Z"] -> !result
```

```sh
printf hello | ./meshwork.exe script ./examples/education/command.mesh
```

The first value is executed directly. Meshwork does not invoke a shell, expand variables, or interpret redirects. The child receives UTF-8 text on stdin and must return UTF-8 text on stdout. It inherits the caller's operating-system permissions, so run only trusted scripts.

## A reusable interaction

`examples/education/review.mesh` is a reusable script:

```text
?draft -> copy -> !preview, held
held, ?approval -> release -> !final
```

`examples/education/book.mesh` connects to it with the concise same-name form:

```text
?page -> trim -> draft
draft, ?approval -> [review] -> !preview, !final
```

Brackets compose a sibling `.mesh` file. A caller can also map the child's public ports onto local names:

```text
draft=cleaned, approval=decision -> [review] -> preview=shown, final=published
```

The left side of `=` names the child interface. The right side names the caller place and may carry `?` or `!`. Private child places and steps cannot be named. See [cohesion and coupling](cohesion-and-coupling.md) for the structural guarantees and remaining lower-level limitations. Run the example with:

```sh
./meshwork.exe script -trace ./examples/education/book.mesh "page=  One page.  "
```

The script emits `preview`, then asks for approval. Type `yes` to place an Approval token containing the preview token's complete typed hash. `release` accepts that exact content.

This is content identity, not user authentication. Identical content has an identical approval hash, and the terminal convention does not establish who approved it.

## Why composition cannot become a function call

A reusable graph can produce one public output before another public input arrives. The review script produces `preview` before it receives `approval`.

The automatic example feeds that early output to a verifier:

```text
?page -> trim -> draft
draft, approval -> [review] -> preview, !final
preview, ?expected -> verify -> approval
```

```sh
./meshwork.exe script -trace ./examples/education/automatic.mesh \
  "page=  One page.  " "expected=One page."
```

From outside `review`, this appears circular. After Meshwork expands the composed graph, the dependency sequence is:

```text
trim -> copy -> verify -> release
```

The compiler checks one-shot acyclicity after composition. If it treated `[review]` as an opaque function that waited for every input, the script would deadlock. Tests require the nested version to expose its preview at the same point as the flat version.

This leads to the educational layer's central design rule:

> Extracting steps into a reusable graph must preserve which outputs can become available before which inputs arrive.

## Inspect the lowered graph

```sh
./meshwork.exe script -plan ./examples/education/book.mesh
./meshwork.exe script -plan -remote trim ./examples/education/book.mesh
```

The plan reports the inferred boundary and the fully expanded canonical graph. The second command also shows the HTTP transport bindings that placement adds. This is the escape hatch from concise syntax to exact machine behavior.

## Protect remote operations

Use the [mutual HTTPS guide](https.md) to issue, inspect and rotate certificates and secure both the invocation and input fetch. Plain HTTP examples below are intended for loopback.

## Move an operation to HTTP

For a temporary loopback worker in the same process:

```sh
./meshwork.exe script -trace -remote trim \
  ./examples/education/book.mesh "page=  One page.  "
```

For a separately running worker, set the same nonempty token in both terminals.

POSIX shells:

```sh
export MESHWORK_SCRIPT_WORKER_TOKEN="replace-this-temporary-value"
./meshwork.exe script-worker --operation trim --listen 127.0.0.1:8081
```

```sh
export MESHWORK_SCRIPT_WORKER_TOKEN="replace-this-temporary-value"
./meshwork.exe script -trace -remote trim -endpoint http://127.0.0.1:8081 \
  ./examples/education/book.mesh "page=  One page.  "
```

PowerShell:

```powershell
$env:MESHWORK_SCRIPT_WORKER_TOKEN = "replace-this-temporary-value"
.\meshwork.exe script-worker --operation trim --listen 127.0.0.1:8081
```

```powershell
$env:MESHWORK_SCRIPT_WORKER_TOKEN = "replace-this-temporary-value"
.\meshwork.exe script -trace -remote trim -endpoint http://127.0.0.1:8081 `
  .\examples\education\book.mesh "page=  One page.  "
```

The authority owns all places, reservations, output locks, and commits. The worker fetches reserved inputs and returns proposed outputs through the existing `meshwork.executor.v1` protocol. A remote failure produces no committed output for that operation.

Plain HTTP workers export only the named educational built-ins. For operator-defined filters, use [command exports over mutual HTTPS](command-exports.md). Inline commands remain local. The example server uses plain HTTP and bearer-token authorization. Keep it on loopback or a suitably protected private network. Multi-host use also requires `-authority-listen` and a worker-reachable `-authority-advertise` origin.

## Scope

This first layer supports:

- one-shot acyclic graphs
- one producer and one consumer per private place
- immutable typed values
- sibling-script composition
- ready-wave concurrency
- interactive public inputs
- trusted local Text commands
- local or HTTP educational built-ins and named HTTPS command exports

It does not yet provide:

- cycles within a record or dynamic graph structure
- crash recovery for in-flight commands
- automatic retries without an explicit policy
- automatic reversal of arbitrary external effects
- schemas beyond nominal token types
- organizational identity enrollment or revocation services
- caller-supplied remote executable paths or arguments

The session driver waits for every operation in a ready wave before advancing. A slow independent operation can therefore delay observation of a faster sibling. The runtime still commits each operation independently.

## Evaluating the idea

Give a new reader only the first lesson, then ask them to:

1. Predict the first available output of `book.mesh`.
2. Identify what waits for approval.
3. Extract the review steps without changing behavior.
4. Connect the preview to `verify`.
5. Move `trim` to the HTTP worker.
6. Explain a failed worker from the plan and trace.

Measure correct predictions, completion time, documentation lookups, and edits outside the intended component. Compare the same tasks with a shell script and the full YAML graph format. The strongest evidence for this layer is that readers can predict behavior after learning a very small vocabulary.

## Pause and resume

Choose a new directory per run. These commands run in separate processes.

```sh
./meshwork.exe script -state job42 examples/education/compare.mesh first=hello
./meshwork.exe script -state job42 examples/education/compare.mesh second=hello
```

At a missing input, Meshwork writes a private checkpoint, reports the wait on stderr and exits successfully. The second invocation restores committed steps and typed tokens, including private places. Already printed outputs stay suppressed. Use the same script and placement. The CLI checks a plan fingerprint and a checksum. Protect the directory like the data it contains. Checksums detect corruption and offer no protection against an attacker who can write state.

Only one process can own the run. A completed run cannot be reused. After an unexpected exit during execution, inspect the lock and claimed state and reconcile external effects before starting another run. This is a local filesystem protocol for explicit waits. It provides no automatic recovery from a crash mid-command or guarantees about stdout delivery.

## Retry a repeatable operation

`meshwork script -retry trim=3 -trace examples/education/clean.mesh text=hello` allows up to three attempts including the first. Repeat the flag to select other operations. Use a transition name from `-plan` to target one instance, including a local command. By selecting it you assert that repeating the effect is safe even when a remote response was lost. The CLI retries operation failures with exponential delays from 100 ms capped at 30 seconds. Cancellation interrupts a delay. Verification and release decisions are excluded. The Go session accepts a per-transition error predicate for finer control. Exhaustion ends the session.

## Run an ongoing stream

```sh
printf '%s\n' '{"first":" a ","second":"a"}' '{"first":"a","second":"b"}' | ./meshwork.exe script -stream examples/education/compare.mesh
```

Each line supplies exactly one string per public input. Expect `{"same":true}` then `{"same":false}`. A single authority and marking serve all records. Each new record starts after all previous outputs have been drained and written. A slow consumer applies backpressure. EOF completes the stream. Interrupting the CLI closes the input. Malformed, incomplete, duplicate or oversized input (4 MiB line limit) and execution errors stop the stream. Prior records remain committed. Use `-state` separately for interactive waits.

## Require a signature for a saved review

Run key generation and signing on the reviewer's machine. The example uses relative paths to show which files move. Enroll the public key through a trusted channel. Keep the private key off the execution host. Go 1.27+ builds default to ML-DSA-65. Use `-algorithm ed25519` for explicit classical compatibility.

```sh
./meshwork.exe approval keygen -dir alice
./meshwork.exe script -state job1 -approver alice/public.pem examples/education/book.mesh page=proposal
./meshwork.exe approval sign -key alice/private.pem -request job1/request.json -out proof.json
./meshwork.exe script -state job1 -approver alice/public.pem -proof proof.json examples/education/book.mesh
```

Check the displayed preview, run and plan before typing yes. The request includes the plaintext preview. Protect it during transfer. A signature authenticates control of the enrolled key. The host checks a domain-separated message covering the preview, random run ID, plan, approval port and signing time. Proofs are valid for 24 hours with synchronized clocks. A different key, missing policy, stale proof or raw approval cannot resume a signed wait. The local release operation checks content again. The caller must enforce this mode at launch and protect the state directory. The plain interactive example remains a demonstration. Use a new run to change signer policy.

## Compensate a committed external effect

Pass `-compensate undo.json` to opt in. Select exact steps from `-plan`. For a transition that reserves inventory and returns a reservation ID, a rule might be

```json
[{"Step":"/script/steps/s1","Command":["./cancel-reservation"]}]
```

The trusted local executable receives a JSON receipt on stdin with `Step` and `Outputs` keyed by local port. Return an effect-specific identifier from the forward action. Undo only resources owned by that receipt. A terminal execution failure triggers compensations in reverse dependency order, with a 30-second deadline per command. Independent siblings have no defined commit order. Undo failures are reported alongside the original failure and remaining commands still run. Make handlers idempotent.

A saved wait retains receipts and pins the rule file digest. A completed stream record is final before output delivery. A failed record compensates only its own committed actions. Automatic retry of a compensated step is rejected. An interrupted process, an effect whose response was lost, an effect inside a failed step and failed compensation all require reconciliation. This mechanism cannot make arbitrary external systems transactional.
