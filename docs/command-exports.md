# Export an existing program as a named operation

The worker operator chooses a trusted program and its fixed arguments. A script names the operation and supplies one UTF-8 Text token. This lets a laptop call a tool installed only on the worker. No executable path or argument list crosses the network.

## Try the uppercase example

Complete the [mutual HTTPS setup](https.md) and provide the same secret to both processes. In a new terminal use the operator manifest in [exports.json](../examples/education/exports.json). Adjust the absolute path for your machine. The sample requires tr.

```json
[{"name":"uppercase","argv":["/usr/bin/tr","a-z","A-Z"],"timeout":"5s"}]
```

Start the worker. The manifest is local to the worker and read at startup. Restart the worker to change exports.

```sh
./meshwork.exe script-worker -exports examples/education/exports.json -tls ../mw-worker -listen 127.0.0.1:8443 -authority-origin https://127.0.0.1:9443
```

The entire [script](../examples/education/uppercase.mesh) is

```text
?text -> uppercase -> !result
```

Run the caller in another terminal.

```sh
./meshwork.exe script -remote uppercase -tls ../mw-authority -endpoint https://127.0.0.1:8443 -authority-listen 127.0.0.1:9443 examples/education/uppercase.mesh text=hello
```

Expect `HELLO`. Add `-stream` before the filename and omit `text=hello` to process one object such as `{"text":"hello"}` per line.

## Operational boundaries

- A worker can expose several named filters. The CLI places one selected operation name per invocation. A worker manifest cannot override built-ins. Unknown names fail capability negotiation before execution. Choose versioned names when program behavior changes.
- Each invocation uses a fresh temporary working directory, a minimal process environment without inherited worker credentials and direct argument passing. The child reads stdin and returns stdout. Input and output are each limited to 512 KiB. The transport also limits encoded messages. The worker discards child stderr and returns generic failure details.
- Export only trusted programs that treat input as data. Avoid interpreters that evaluate stdin. Use an unprivileged account or isolated container with dedicated filesystem and network permissions. A temporary directory provides no OS isolation. The timeout cancels the direct child. Supervise descendants and enforce memory and CPU limits outside Meshwork.
- Four commands can run at once per manifest. A busy worker rejects additional invocations. Set a positive timeout no longer than 10 minutes. All authorized clients of the worker can invoke its exports. Separate workers and trust domains for different permissions.
- A lost response can leave an external effect with no confirmed receipt. Use idempotent operations for retries and reconcile ambiguous outcomes before reissuing a command.
