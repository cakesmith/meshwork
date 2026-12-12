# Mutual HTTPS for Meshwork

The HTTPS plugin wraps the existing HTTP/JSON protocol. The authority authenticates the worker and the worker authenticates the authority. Both directions use TLS 1.3 or later with hybrid ML-KEM key exchange. The worker also checks its bearer token and accepts input URLs only from its configured HTTPS authority origin. Hostname verification and role checks apply in both directions.

## Local setup

Use a patched Go 1.27+ toolchain for the default ML-DSA-65 certificate signatures. Run these commands from the repository root with a new private directory outside the checkout for key material. Here the parent directory is private.

```sh
go build -o meshwork.exe ./cmd/meshwork
./meshwork.exe cert init -dir ../mw-ca
./meshwork.exe cert issue -ca ../mw-ca -dir ../mw-worker -role worker
./meshwork.exe cert issue -ca ../mw-ca -dir ../mw-authority -role authority
./meshwork.exe cert inspect -dir ../mw-worker
```

The default host names are localhost and 127.0.0.1. For separate machines pass `-hosts worker.example.org` and `-hosts authority.example.org` respectively at issuance. The CA directory contains a signing key. Keep it offline. Transfer each identity directory privately only to its intended host. Protect the files with OS permissions or ACLs and use a dedicated CA per trust boundary. Every credential of the trusted peer role is eligible. The worker additionally requires a shared token. Provide a fresh high-entropy `MESHWORK_SCRIPT_WORKER_TOKEN` through the environment of each process.

Start the worker in one terminal.

```sh
./meshwork.exe script-worker -tls ../mw-worker -operation trim -listen 127.0.0.1:8443 -authority-origin https://127.0.0.1:9443
```

In a second terminal, run the caller.

```sh
./meshwork.exe script -tls ../mw-authority -remote trim -endpoint https://127.0.0.1:8443 -authority-listen 127.0.0.1:9443 -trace examples/education/clean.mesh "text=  hello  "
```

For non-loopback listeners set `-authority-advertise` to the same reachable HTTPS origin pinned by the worker. The scenario deployment equivalent of `-tls` is a top-level `tls_dir` path on the authority. Use `https.Open` and `remote.SecureExecutorHandler` on custom Go workers. Serve with the profile's server configuration. The script CLI requires an explicit endpoint for HTTPS. Original loopback HTTP demos remain separate.

## Renew, rotate and inspect

```sh
./meshwork.exe cert renew -ca ../mw-ca -dir ../mw-worker
./meshwork.exe cert inspect -dir ../mw-worker
```

Renewal generates a new key and serial and preserves the role and DNS/IP names. Run renewal on the signing host and atomically install the new `identity.pem` if the service runs elsewhere. Clients and servers reload the key pair on every new handshake. The plugin disables session tickets and connection reuse for protocol clients. This costs a handshake per exchange. Existing in-flight connections can finish. Leaf lifetimes are capped at 30 days and at CA expiry. The CA lasts one year. Monitor the UTC expiry reported by inspect and schedule renewals before then.

For a planned CA change, distribute a `ca.pem` bundle containing old and new **public** roots, restart both roles to reload trust, issue and roll out new identities, then remove the old root and restart. After compromise replace affected trust and tokens immediately. There is no online revocation check or hosted certificate service. External issuers may provision a PEM key pair with the same file names, both client and server EKUs, host SANs and one role URI (`urn:meshwork:authority` or `urn:meshwork:worker`).

## Algorithm policy

Go 1.24+ supports the required X25519MLKEM768 group. Go 1.26+ builds also offer the P-256 and P-384 ML-KEM hybrids. Classical-only exchange fails. For deployments that require classical certificates, deliberately pass `-algorithm ed25519` to init, issue and renew. That retains hybrid key exchange with classical authentication. Older Go builds reject unsupported algorithms without falling back. The base module still targets Go 1.23. Keep both peers current and rerun the handshake tests when changing toolchains. See [Go TLS configuration](https://pkg.go.dev/crypto/tls#Config), [Go 1.27](https://go.dev/doc/go1.27) and [NIST crypto agility guidance](https://csrc.nist.gov/pubs/cswp/39/upd1/considerations-for-achieving-crypto-agility/final).
