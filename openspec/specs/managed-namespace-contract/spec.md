# managed-namespace-contract Specification

## Purpose

Define the managed namespace metadata contract (`kelm.riftonix.io/managed: "true"` opt-in, optional grouping/TTL/update metadata with explicit empty-value rejection, deterministic `<namespace>:standalone` isolation), live watch reconciliation across standalone and grouped namespaces, and unified fail-fast startup validation for controller environment variables.

## Requirements

### Requirement: Minimal managed namespace opt-in

The controller SHALL manage any non-ignored namespace labeled `kelm.riftonix.io/managed: "true"` without requiring `kelm.riftonix.io/env.name`, `kelm.riftonix.io/ttl.removal`, or `kelm.riftonix.io/updateTimestamp`. Namespaces without `kelm.riftonix.io/managed: "true"` SHALL be ignored.

#### Scenario: Namespace with only the managed label is scheduled

- **GIVEN** a non-ignored namespace `demo` has label `kelm.riftonix.io/managed: "true"` and no `env.name`, `ttl.removal`, or `updateTimestamp` metadata
- **WHEN** Kelm discovers or receives a watch event for `demo`
- **THEN** Kelm schedules `demo` as a standalone environment using the configured default removal TTL counted from its `CreationTimestamp`

#### Scenario: Unmanaged namespace is ignored

- **GIVEN** a namespace lacks `kelm.riftonix.io/managed: "true"`
- **WHEN** Kelm discovers namespaces or watches cluster events
- **THEN** Kelm ignores the namespace and does not schedule removal or report it as invalid

### Requirement: Standalone environment isolation without env.name

When `kelm.riftonix.io/env.name` is absent on a managed namespace, Kelm SHALL assign it the deterministic standalone environment identifier `<namespace>:standalone` and SHALL NOT link or merge it with any other namespace, including groups whose explicit `kelm.riftonix.io/env.name` equals `<namespace>`. When `kelm.riftonix.io/env.name` is explicitly present with an empty value (`""`), Kelm SHALL reject the namespace as `invalid_annotations`.

#### Scenario: Standalone namespace does not collide with identically named group

- **GIVEN** managed namespace `app1` has no `kelm.riftonix.io/env.name` label and managed namespace `app2` has `kelm.riftonix.io/env.name: "app1"`
- **WHEN** Kelm collects environments
- **THEN** Kelm produces two independent environments: `app1:standalone` containing only `app1`, and `app1` containing only `app2`

#### Scenario: Explicitly empty env.name label is rejected

- **GIVEN** a managed namespace explicitly sets `kelm.riftonix.io/env.name: ""`
- **WHEN** Kelm validates the namespace
- **THEN** Kelm skips scheduling it and reports it under `invalid_annotations` with environment identifier `<namespace>:standalone`

### Requirement: Configurable default removal TTL with fail-fast validation

The controller SHALL read `DEFAULT_REMOVAL_TTL` (default `24h`, also set in `deploy/helm/values.yaml`) as a positive Go duration and SHALL fail startup if the configured value is not a valid positive duration. When `kelm.riftonix.io/ttl.removal` is absent on a managed namespace, Kelm SHALL apply `DEFAULT_REMOVAL_TTL`. When `kelm.riftonix.io/ttl.removal` is explicitly present with an empty (`""`) or unparseable value, Kelm SHALL reject the namespace as `invalid_annotations`.

#### Scenario: Default removal TTL applies when ttl.removal is omitted

- **GIVEN** `DEFAULT_REMOVAL_TTL` is `"12h"` and a managed namespace omits `kelm.riftonix.io/ttl.removal`
- **WHEN** Kelm schedules the environment
- **THEN** the environment uses a `12h` removal TTL

#### Scenario: Invalid DEFAULT_REMOVAL_TTL fails controller startup

- **GIVEN** `DEFAULT_REMOVAL_TTL` is set to `"24"`, `"0s"`, or `"-1h"`
- **WHEN** the controller starts
- **THEN** startup fails immediately with a descriptive configuration error

#### Scenario: Explicitly empty or malformed ttl.removal is rejected

- **GIVEN** a managed namespace explicitly sets `kelm.riftonix.io/ttl.removal: ""` or `kelm.riftonix.io/ttl.removal: "not-a-duration"`
- **WHEN** Kelm validates the namespace
- **THEN** Kelm skips scheduling it and reports it under `invalid_annotations`

### Requirement: Optional updateTimestamp annotation

When `kelm.riftonix.io/updateTimestamp` is absent on a managed namespace, Kelm SHALL calculate removal expiry using the namespace's `CreationTimestamp` (or the latest group creation/update timestamp across a multi-namespace group). When `kelm.riftonix.io/updateTimestamp` is explicitly present with an empty (`""`) or non-RFC-3339 value, Kelm SHALL reject the namespace as `invalid_annotations`.

#### Scenario: Absent updateTimestamp uses namespace creation time

- **GIVEN** a standalone managed namespace omits `kelm.riftonix.io/updateTimestamp` and has `ttl.removal: "1h"`
- **WHEN** Kelm calculates expiry
- **THEN** `ExpiresAt` equals `CreationTimestamp + 1h`

#### Scenario: Explicitly empty or malformed updateTimestamp is rejected

- **GIVEN** a managed namespace explicitly sets `kelm.riftonix.io/updateTimestamp: ""` or `kelm.riftonix.io/updateTimestamp: "not-a-time"`
- **WHEN** Kelm validates the namespace
- **THEN** Kelm skips scheduling it and reports it under `invalid_annotations`

### Requirement: Live watch reconciliation for standalone namespaces and group transitions

The watch loop SHALL immediately reconcile standalone namespaces on `ADDED`, `MODIFIED`, and `DELETED` events without requiring an `env.name` label selector. When a managed namespace transitions between standalone and a named group (or between groups), the watch loop SHALL immediately cancel and reconcile both its previous environment and its new environment without waiting for periodic resync.

#### Scenario: Standalone namespace added and deleted via watch

- **GIVEN** the controller is watching managed namespaces
- **WHEN** a standalone namespace `demo` (`kelm.riftonix.io/managed: "true"`) is added and later deleted
- **THEN** watch immediately schedules `demo:standalone` on add and removes `demo:standalone` from countdowns and metrics on delete

#### Scenario: Namespace moves from standalone to a named group via watch

- **GIVEN** standalone namespace `demo` is currently scheduled as `demo:standalone`
- **WHEN** `kelm.riftonix.io/env.name: "preview"` is added to `demo`
- **THEN** watch immediately cancels and removes `demo:standalone` and schedules `preview` containing `demo`

### Requirement: Unified fail-fast startup validation for controller environment variables

The controller SHALL validate all runtime environment variables at startup before serving traffic or reconciling namespaces: unset or empty values SHALL use documented defaults (`DELETION_RETRY_DELAY=1h`, `WATCH_RETRY_DELAY=10s`, `RESYNC_INTERVAL=5m`, `DEFAULT_REMOVAL_TTL=24h`, `HOOKS_ENABLED=false`, `IGNORED_NAMESPACES=default,kube-system,kube-node-lease,kube-public`), and any invalid configured value SHALL fail controller startup with a descriptive error.

#### Scenario: Failed deletion schedules retry using DELETION_RETRY_DELAY

- **GIVEN** `DELETION_RETRY_DELAY` is `"30m"` and a namespace deletion attempt times out or errors
- **WHEN** Kelm schedules the retry countdown
- **THEN** the retry countdown duration is `30m`

#### Scenario: Invalid timing duration fails controller startup

- **GIVEN** `DELETION_RETRY_DELAY`, `WATCH_RETRY_DELAY`, or `RESYNC_INTERVAL` is set to `"not-a-duration"`, `"0s"`, or `"-5s"`
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error

#### Scenario: Non-boolean HOOKS_ENABLED fails controller startup

- **GIVEN** `HOOKS_ENABLED` is set to `"yes"`, `"1"`, or `"TRUE"`
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error

#### Scenario: Non-empty IGNORED_NAMESPACES with no valid entries fails startup

- **GIVEN** `IGNORED_NAMESPACES` is set to `", ,"` (non-empty with zero namespace names)
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error
