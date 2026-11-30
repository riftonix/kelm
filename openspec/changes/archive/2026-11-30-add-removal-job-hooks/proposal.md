# Environment Job Hooks

## Why

### Current Solution

Kelm runs Zarf package removal and registry pruning with the Go code shipped in its own release, then deletes the namespaces in the expired environment.

### Business Problems

Updating Kelm can change how it removes environments that were deployed with an older Zarf version or different removal arguments. Storing the removal instructions when CI deploys an environment lets that environment retain the cleanup behavior it was deployed with.

## What Changes

### Scope

- Add experimental deployment-defined Job hooks on managed namespaces with `kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post`. Resolve the image and arguments at deployment time. The initial hook points run around TTL-based environment removal.
- Keep the existing per-environment expiration callbacks. Different groups can be removed concurrently. Include `kelm.riftonix.io/updateTimestamp` when calculating removal expiry. Run pre-removal hooks before deleting the group and post-removal hooks only after all its target namespaces are gone.
- Run hook Jobs in the `kelm` namespace with a dedicated ServiceAccount. Give failed hooks bounded retries, then skip the rest of their phase. A failed pre-removal hook does not block namespace deletion.
- Disable hooks by default (`hooks.enabled: false`). A namespace deletion retry can repeat pre-removal hooks. Pending post-removal hooks can be lost on restart or when resync rebuilds a partially deleted group without their declarations.
- **BREAKING:** Kelm 0.2.0 removes built-in Zarf cleanup, its dependencies, and its controller and Helm configuration. Uninstall the previous operator release before installing 0.2.0; in-place upgrade is unsupported. Environments without hooks use ordinary namespace deletion, including existing Zarf environments that have not migrated to hooks.
- Document the experimental contract, retry and restart limitations, and migration. Verify the callback with a fake Kubernetes client and render the chart locally.

### Non-Goals

- Persist removal records, retain terminal hook status across controller restarts, or provide configurable hook failure policies in the experimental release.
- Deliver alerts or build an automated retry interface for terminal failures.
- Add hook points for lifecycle events other than TTL-based removal in this release.
- Change application release versions, Flux behavior, or deployment pipelines outside this repository.

## Capabilities

### New Capabilities

- `environment-removal-hooks`: Experimental per-environment hook plans, sequential execution around TTL-based removal, and continue-on-failure handling.

### Modified Capabilities

None.

## Impact

### Users and Business Processes

- Deployment CI can save the commands and Zarf image version alongside the environment it creates.
- Cluster operators can enable experimental Job hooks, configure retries and deadlines, and investigate failures through Job status, Pod logs, and Kelm logs while they are retained.

### Systems and Components

- The Kelm controller, Kubernetes client integration, and Helm chart gain support for hook execution. Zarf-specific code and RBAC are retired.

### Data and Integrations

- The managed namespace contract gains two optional annotations. Kubernetes Jobs run in the `kelm` namespace. Active removal state is in memory and is lost when the controller restarts.
