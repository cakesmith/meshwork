# Meshwork

Meshwork is a toolkit for authoring, executing, and deploying composable, Petri-net style graph systems.

## Learn the model with a script

Start with the [runnable lessons](examples/education/README.md). Each exercise asks you to predict a result and checks it with the CLI.

The experimental educational layer reduces the first lesson to one line:

```text
?text -> trim -> !result
```

```sh
go run ./cmd/meshwork script ./examples/education/clean.mesh "text=  hello  "
```

Read it as "what it takes, what does the work, what it makes." A question mark exposes an input, an exclamation mark exposes an output, and an ordinary name connects steps. The compiler expands the script into the same typed, 1-safe Meshwork graph used by YAML, Go, and remote executors.

The [educational scripts guide](docs/scripts.md) develops this into parallel work, reusable scripts, human approval, automatic verification, local commands, and HTTP execution. The [cohesion and coupling guide](docs/cohesion-and-coupling.md) explains the component boundaries Meshwork enforces and the design decisions it leaves to authors.

The script CLI also supports [saved waits, retries, recurring input, signed review and undo handlers](docs/scripts.md), [mutual HTTPS and certificate renewal](docs/https.md) and [named remote commands](docs/command-exports.md). Start with the one-line example. These features are opt-in. Build with Go 1.27 or later for ML-DSA signatures and the full HTTPS walkthrough.

## Use the examples

Prerequisite: Go 1.23 or later. The commands below use `go run`, so no installation is required.

### 1. Inspect the smallest graph

The distributed example starts with a NAND graph and its adjacent consumer-owned Go implementation: [graph.nand.meshwork.yaml](examples/distributed/primitives/implementation/graph.nand.meshwork.yaml) and [logic.nand.go](examples/distributed/primitives/implementation/logic.nand.go).

Validate the primitive repository without executing its implementation:

```powershell
go run ./cmd/meshwork validate ./examples/distributed/primitives
```

### 2. Execute the NAND truth table

The [NAND scenarios](examples/distributed/composites/tests/tests.scenarios.nand.meshwork.yaml) provide the four input/output cases. The composites repository declares its primitives dependency in [meshwork.repositories.yaml](examples/distributed/composites/meshwork.repositories.yaml), so the command can infer the repository root from the scenario file:

```powershell
go run ./cmd/meshwork execute --scenario ./examples/distributed/composites/tests/tests.scenarios.nand.meshwork.yaml
```

### 3. Reuse NAND to make OR

The [OR graph](examples/distributed/composites/logic/graph.or.meshwork.yaml) composes the primitive graph. Run its [truth-table scenarios](examples/distributed/composites/tests/tests.scenarios.or.meshwork.yaml):

```powershell
go run ./cmd/meshwork execute --scenario ./examples/distributed/composites/tests/tests.scenarios.or.meshwork.yaml
```

### 4. Compose the MUX

The [MUX graph](examples/distributed/composites/logic/graph.mux.meshwork.yaml) builds on the same primitives and composites. Execute its eight cases:

```powershell
go run ./cmd/meshwork execute --scenario ./examples/distributed/composites/tests/tests.scenarios.mux.meshwork.yaml
```

### 5. Run a persistent adapter

The [NAND adapter scenario](examples/distributed/composites/run.scenario.nand.meshwork.yaml) turns graph source places into NDJSON stdin and graph sink places into NDJSON stdout. Build the CLI once, then keep the process running while sending frames:

```powershell
go build -o meshwork.exe ./cmd/meshwork
.\meshwork.exe execute --scenario ./examples/distributed/composites/run.scenario.nand.meshwork.yaml
# Type {"place":"A","value":true}, then {"place":"B","value":true}.
# The process emits {"place":"/logic/nand/Q","value":false}; press Ctrl+C to stop it.
```

The adapter runs until its parent terminates it; EOF is not a stop signal. See [scenario and adapter details](docs/linker.md#scenarios).

## Check your work

```powershell
go test ./...
go vet ./...
go test -race ./...
```

If the default Go caches are unavailable, use the repository caches:

```powershell
$env:GOCACHE = Join-Path (Get-Location) '.cache/go-build'
$env:GOMODCACHE = Join-Path (Get-Location) '.cache/go-mod'
```

## How Meshwork works

Graphs define places, transitions, sealed component boundaries, and references to other graphs. Scenarios supply inputs and expectations. Execution bindings connect transitions to Go functions, local commands, or remote executors. Read the [Meshwork overview](docs/overview.md) for the model and runtime, the [CLI reference](docs/linker.md) for graph files and commands, [cohesion and coupling](docs/cohesion-and-coupling.md) for component contracts, and [clocks and timeouts](docs/timing.md) for timed execution.

## Use Meshwork in another repository

Install the standalone CLI with Go 1.23 or later.

```sh
go install github.com/cakesmith/meshwork/cmd/meshwork@REVISION
```

Use a commit or tag containing the `github.com/cakesmith/meshwork` module path. From an existing checkout at that revision, `go install ./cmd/meshwork` builds the same command.

Consumer repositories can bind their own commands through YAML and run them with `meshwork execute`. See [local subprocess execution](docs/subprocess.md) for file staging, artifact digests, and a binding example.

## Remote transition executors

Graph files can declare explicit place types, local ports and arc transports. The CLI can execute a selected graph using native and remote executors under one authority:

```powershell
go run ./cmd/meshwork execute --scenario ./examples/remote/tests.scenarios.nand.meshwork.yaml --deployment ./examples/remote/deployment.yaml ./examples/remote
```

Start the executor first as described in [remote execution](docs/remote-execution.md). That guide includes the compiled Go executor, a Python interoperability example, per-transition overrides, and protocol limits.
