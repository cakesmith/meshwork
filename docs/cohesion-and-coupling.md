# Cohesion and coupling

Meshwork makes dependencies part of the executable model. It can enforce structural boundaries and reveal communication between operations. It cannot determine whether two business responsibilities belong together. That semantic decision still belongs to the author.

## What the model provides

| Design property | Meshwork mechanism | Result |
| --- | --- | --- |
| Focused script component | `meshwork script -check FILE` finds weakly disconnected workflows | CI can flag scripts that may bundle unrelated pipelines |
| Narrow component interface | Only `?inputs` and `!outputs` can be connected by a composing script | Callers cannot name a sibling script's private places or steps |
| Caller-owned vocabulary | `child_port=local_place` aliases connect a public child port to a caller name | A caller does not leak the child's names through its own graph |
| Stable operation contract | Implementations receive named, nominally typed local ports | Namespace relocation and placement do not change implementation inputs |
| Visible communication | Places and arcs carry immutable tokens, and fan-out requires an explicit operation | Shared data flow can be inspected in the graph |
| Independent deployment | Deployment selects native or remote executors separately from graph logic | Moving an operation does not rewrite its neighbors |
| Failure containment | A transition reserves its inputs and output places, then commits atomically | A failed operation does not partially alter its connected marking |

These mechanisms promote low coupling between components. They do not remove data dependencies. If one component requires another component's output, that dependency remains visible as a typed connection.

## Check for one cohesive workflow

This is structurally cohesive because all three steps participate in publishing one page:

```text
?page -> trim -> cleaned
draft=cleaned, approval=approval -> [review] -> preview=shown, final=!published
shown, ?expected -> verify -> approval
```

The design check reports this because the two steps share no workflow:

```text
?page -> trim -> !cleaned
?title -> trim -> !heading
```

```sh
meshwork script -check unrelated.mesh
```

Put those responsibilities in separate scripts when they have separate reasons to change. A higher-level application can run both components when it genuinely needs both.

The check is deliberately opt-in and structural. Independent paths can serve one legitimate orchestration purpose, and connected steps can still have unrelated business purposes. Reviews should ask whether the component has one reason to change, whether every public port belongs to that purpose, and whether its name describes the whole workflow.

## Compose through public ports

The reusable `review.mesh` component owns the names `draft`, `approval`, `preview`, and `final`. A caller may keep its own vocabulary:

```text
draft=cleaned, approval=?decision -> [review] -> preview=!shown, final=!published
```

The left side of each `=` is a public port of `review`. The right side is a place in the caller. Prefix the caller place with `?` or `!` when it is also part of the caller's public boundary. Omitting `=` retains the concise same-name form.

Changing a private place or step inside `review.mesh` requires no caller rewiring. Renaming or changing the type of a public port is an interface change and should affect callers.

## Lower-level graphs

The canonical Go and YAML graph APIs remain an open composition layer. Namespaces, references, and bindings make coupling explicit, but they can expose more of a definition than the educational script boundary permits. Use separate namespaces, bind source and sink places, keep transition implementation ports local, and treat direct references to another definition's internal names as design debt.

Adding sealed, typed boundaries to general graph definitions is the remaining step before Meshwork can enforce the same encapsulation for every authoring format. Until then, the strong component-boundary guarantee described above applies to `.mesh` scripts.
