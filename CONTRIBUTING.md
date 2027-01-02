# Contributing to kh

Thank you for your interest in contributing to `kh`.

## Getting started

Follow [`SETUP.md`](SETUP.md) for prerequisites, building from source, and connecting a model provider.

## Development workflow and testing

Read [`features/development.md`](features/development.md) before making code changes. It defines the package test layout, fixture isolation rules, and pre-commit review gates.

Run the checks that match your change from the repository root:

```bash
go build ./cmd/kh
go test ./...
```

When changing frontend source under `web/`, also run:

```bash
cd web && npm test && npm run build
```

Format changed Go files with `gofmt` and check whitespace with `git diff --check`. Complete the pre-commit review gates in [`features/development.md`](features/development.md#before-every-commit) before committing.

## Documentation and diagrams

Update the owning feature page and diagrams when behavior changes. Follow [`features/CONTRIBUTING.md`](features/CONTRIBUTING.md) for documentation ownership, history updates, repository decisions, and SVG diagram rules.

## Coding agents

Coding agents working in this repository start with [`AGENTS.md`](AGENTS.md) for the canonical reading order and working rules.

## Pull requests

- Keep each pull request focused on one coherent change.
- Run and report the verification checks you executed.
- Exclude secrets, credentials, and personal configuration files.
- Follow the [Code of Conduct](CODE_OF_CONDUCT.md).
- Report security issues privately using [SECURITY.md](SECURITY.md).

## License

Contributions to this repository are governed by the [MIT + No Capture License (MITNC-1.1)](LICENSE).
