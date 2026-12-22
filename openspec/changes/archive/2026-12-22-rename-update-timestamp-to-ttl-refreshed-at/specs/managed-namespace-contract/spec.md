## RENAMED Requirements

- FROM: `### Requirement: Optional updateTimestamp annotation`
- TO: `### Requirement: Optional ttl.refreshed-at annotation`

## MODIFIED Requirements

### Requirement: Minimal managed namespace opt-in

The controller SHALL manage any non-ignored namespace labeled `kelm.riftonix.io/managed: "true"` without requiring `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, `kelm.riftonix.io/ttl.refreshed-at`, or the deprecated `kelm.riftonix.io/updateTimestamp`. Namespaces without `kelm.riftonix.io/managed: "true"` SHALL be ignored.

#### Scenario: Namespace with only the managed label is scheduled

- **GIVEN** a non-ignored namespace `demo` has label `kelm.riftonix.io/managed: "true"` and no `env.name`, `ttl.removal`, `ttl.refreshed-at`, or `updateTimestamp` metadata
- **WHEN** Kelm discovers or receives a watch event for `demo`
- **THEN** Kelm schedules `demo` as a standalone environment using the configured default removal TTL counted from its `CreationTimestamp`

#### Scenario: Unmanaged namespace is ignored

- **GIVEN** a namespace lacks `kelm.riftonix.io/managed: "true"`
- **WHEN** Kelm discovers namespaces or watches cluster events
- **THEN** Kelm ignores the namespace and does not schedule removal or report it as invalid

### Requirement: Optional ttl.refreshed-at annotation

Kelm SHALL accept `kelm.riftonix.io/ttl.refreshed-at` as the primary optional RFC 3339 refresh timestamp annotation with precedence over the deprecated `kelm.riftonix.io/updateTimestamp` alias. Kelm SHALL reject empty or invalid values without falling back, warn when `updateTimestamp` is used or ignored, and fall back to `CreationTimestamp` when both are absent.

#### Scenario: Absent updateTimestamp uses namespace creation time

- **GIVEN** a standalone managed namespace omits both `kelm.riftonix.io/ttl.refreshed-at` and `kelm.riftonix.io/updateTimestamp` and has `ttl.removal: "1h"`
- **WHEN** Kelm calculates expiry
- **THEN** `ExpiresAt` equals `CreationTimestamp + 1h`

#### Scenario: Valid ttl.refreshed-at sets the refresh timestamp

- **GIVEN** a managed namespace sets `kelm.riftonix.io/ttl.refreshed-at` to a valid RFC 3339 timestamp later than `CreationTimestamp` and has `ttl.removal: "1h"`
- **WHEN** Kelm validates the namespace and calculates expiry
- **THEN** `ExpiresAt` equals `ttl.refreshed-at + 1h` and no deprecation warning is logged

#### Scenario: Explicitly empty or malformed ttl.refreshed-at is rejected without fallback

- **GIVEN** a managed namespace explicitly sets `kelm.riftonix.io/ttl.refreshed-at: ""` or `kelm.riftonix.io/ttl.refreshed-at: "not-a-time"`, even if `kelm.riftonix.io/updateTimestamp` is also set to a valid RFC 3339 timestamp
- **WHEN** Kelm validates the namespace
- **THEN** Kelm skips scheduling it and reports it under `invalid_annotations`

#### Scenario: Deprecated updateTimestamp remains backward-compatible with warning

- **GIVEN** a managed namespace omits `kelm.riftonix.io/ttl.refreshed-at` and sets `kelm.riftonix.io/updateTimestamp` to a valid RFC 3339 timestamp later than `CreationTimestamp`
- **WHEN** Kelm validates the namespace and calculates expiry
- **THEN** Kelm logs a deprecation warning and uses `updateTimestamp` to compute `ExpiresAt`

#### Scenario: Explicitly empty or malformed updateTimestamp is rejected

- **GIVEN** a managed namespace omits `kelm.riftonix.io/ttl.refreshed-at` and explicitly sets `kelm.riftonix.io/updateTimestamp: ""` or `kelm.riftonix.io/updateTimestamp: "not-a-time"`
- **WHEN** Kelm validates the namespace
- **THEN** Kelm skips scheduling it and reports it under `invalid_annotations`

#### Scenario: ttl.refreshed-at takes precedence when both annotations are set

- **GIVEN** a managed namespace sets both `kelm.riftonix.io/ttl.refreshed-at` and `kelm.riftonix.io/updateTimestamp` to different valid RFC 3339 timestamps
- **WHEN** Kelm validates the namespace and calculates expiry
- **THEN** Kelm uses `kelm.riftonix.io/ttl.refreshed-at` regardless of which timestamp is later and logs a warning that `kelm.riftonix.io/updateTimestamp` is deprecated and ignored

#### Scenario: Grouped namespaces mix ttl.refreshed-at and deprecated updateTimestamp

- **GIVEN** a multi-namespace group has one member using `kelm.riftonix.io/ttl.refreshed-at` and another member using `kelm.riftonix.io/updateTimestamp`
- **WHEN** Kelm collects environments and calculates expiry
- **THEN** Kelm uses the latest timestamp across all members (and creation timestamps) as the group's removal base time

## ADDED Requirements

### Requirement: Documentation examples for managed namespace onboarding

User-facing documentation (`README.md` and `docs/**`) SHALL reference only `kelm.riftonix.io/ttl.refreshed-at` (omitting `kelm.riftonix.io/updateTimestamp`), SHALL use `helm upgrade --install` in Helm installation examples, and SHALL compute `kelm.riftonix.io/ttl.refreshed-at` dynamically in `docs/tutorials/getting-started.md` while showing a fixed RFC 3339 value only as a comment.

#### Scenario: User-facing docs omit deprecated updateTimestamp

- **WHEN** searching `README.md` and `docs/` for refresh timestamp annotations
- **THEN** only `kelm.riftonix.io/ttl.refreshed-at` is documented and `kelm.riftonix.io/updateTimestamp` is not mentioned

#### Scenario: Helm install examples are idempotent

- **WHEN** inspecting Helm installation commands in `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`
- **THEN** each command uses `helm upgrade --install` instead of `helm install`

#### Scenario: Getting started tutorial computes ttl.refreshed-at dynamically

- **WHEN** a user follows the namespace creation step in `docs/tutorials/getting-started.md`
- **THEN** `kelm.riftonix.io/ttl.refreshed-at` is populated dynamically with the current UTC RFC 3339 timestamp and any fixed timestamp appears only as a comment
