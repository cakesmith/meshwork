# ADR 0001: Add a script-shaped educational layer

Status: Proposed by this pull request

## Context

Meshwork's canonical model is precise, but first-time authors currently encounter graph files, places, transitions, arcs, ports, transports, scenarios, namespaces, and deployment bindings together. That vocabulary makes the implementation inspectable, but it does not yet provide a small first mental model.

The project needs an adoption path that demonstrates composition, concurrency, synchronization, state ownership, and local or remote execution without introducing a second computational runtime.

## Decision

Add an experimental `.mesh` syntax with one line form:

```text
inputs -> operation -> outputs
```

`?` marks a public input, `!` marks a public output, and ordinary names are private places. `[name]` composes a sibling script. A direct JSON argument vector represents a trusted local Text command.

The layer compiles to `meshwork.Graph`, expands composition through `meshwork.Library.Flatten`, instantiates the existing runtime, and uses the existing remote authority/executor protocol. It introduces no alternate token, place, transition, reservation, or commit semantics.

One-shot cycle validation happens after graph expansion. This preserves partial availability across a component boundary. A component may produce one public output before another public input arrives.

The educational CLI ships a small example operation catalog. The public compiler accepts caller-provided signatures, preserving the consuming application's ownership of real transition implementations.

## Consequences

The first lesson has four visible punctuation rules and can run as a local script. Authors can inspect the exact lowered graph with `meshwork script -plan`.

Explicit copy remains necessary for fan-out. State, waiting, and synchronization remain visible as places and dependencies.

Deployment can change an operation's executor and arc transports without changing the script source.

The initial session driver is intentionally limited to finite acyclic execution. It is an educational and experimental surface, not a replacement for streaming execution or the full graph authoring formats.

The syntax does not establish a universal operation catalog, schema language, durable workflow engine, or secure human-approval system.

## Acceptance evidence

Tests must demonstrate:

- a flat script and extracted sibling script expose preview before approval
- output from a composed script can feed a later operation that supplies another composed input
- failure leaves the operation's input marking available and its output empty
- local and HTTP execution produce the same result
- a failed HTTP worker does not commit an output
- invalid fan-out, multiple producers, missing endpoints, arity mismatches, and actual cycles fail before execution
