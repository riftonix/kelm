# Environment Removal Hooks Specification

## Purpose

Run experimental deployment-defined commands as Jobs before and after deletion of an expired environment. Hooks are best effort, always continue to namespace deletion after pre-removal failure, and do not persist removal progress across controller restarts.

## Requirements

### Requirement: Experimental deployment-defined removal hooks

The system SHALL accept `kelm.riftonix.io/hooks.pre` and `kelm.riftonix.io/hooks.post` as optional string annotations containing nonempty YAML lists of steps. Each step SHALL have a unique `name` within its phase, an `image`, a nonempty `command` array, and an optional `args` array. Kelm SHALL run the saved commands without interpreting their purpose or applying its own template substitution.

#### Scenario: Deployment saves version-specific instructions

- **GIVEN** CI rendered a concrete image reference and removal arguments into a managed namespace's annotations
- **WHEN** Kelm is upgraded and the environment later expires
- **THEN** the experimental hooks use the saved image and arguments without resolving current CI variables or expanding Kelm placeholders

#### Scenario: Only one phase is declared

- **GIVEN** a valid plan declares only pre-removal or only post-removal steps
- **WHEN** the environment expires
- **THEN** Kelm skips the missing phase and executes the declared phase at the appropriate point in removal

### Requirement: One removal plan per environment

The system SHALL resolve hooks per environment (`kelm.riftonix.io/env.name`, or `<namespace>:standalone` when `kelm.riftonix.io/env.name` is omitted) and execute each declared phase once per removal attempt. A phase can be declared on one member or repeated identically across members. Kelm SHALL report malformed or conflicting declarations and block deletion of the entire group before running any step.

#### Scenario: A single member carries the plan

- **GIVEN** a group has multiple managed namespaces and one declares the pre-removal phase
- **WHEN** the group expires and the hook succeeds
- **THEN** Kelm runs the phase once and proceeds with deletion of the entire group

#### Scenario: A standalone namespace declares hooks

- **GIVEN** a managed namespace omits `kelm.riftonix.io/env.name` and declares a valid pre-removal phase with hooks enabled
- **WHEN** the standalone environment expires and the hook succeeds
- **THEN** Kelm runs the phase once for `<namespace>:standalone` and proceeds with deletion of that namespace

#### Scenario: Members declare different pre-removal steps

- **GIVEN** two members declare different pre-removal lists
- **WHEN** the group expires
- **THEN** Kelm reports a configuration error, starts no Job, and deletes no member of the group

#### Scenario: One member declares an invalid phase

- **GIVEN** one member has a malformed hook annotation and another member has a valid declaration or no hooks
- **WHEN** the environment expires
- **THEN** Kelm reports which declaration is invalid and leaves all members in place

### Requirement: Removal without hooks

The system SHALL delete expired environments without hook annotations through ordinary namespace deletion. Kelm SHALL NOT perform built-in Zarf cleanup or interpret legacy Zarf metadata as removal instructions.

#### Scenario: Older Zarf environment expires

- **GIVEN** a managed environment has only legacy Zarf metadata and no hook annotations
- **WHEN** the environment expires
- **THEN** Kelm deletes its namespaces without removing the package through Zarf, pruning the registry, or creating hook Jobs

#### Scenario: Ordinary environment expires

- **GIVEN** an environment has no hook annotations
- **WHEN** it expires
- **THEN** Kelm deletes its namespaces through the existing namespace removal path without creating hook Jobs

### Requirement: Hooks require enablement

The system SHALL disable experimental hooks by default (`HOOKS_ENABLED: "false"` in `deployments.controller.containers.kelm.env` and `generic.hooksRbac.enabled: false` in `deploy/helm/values.yaml`) and run a valid hook plan when explicitly enabled. If hooks are disabled and hook annotations are present, Kelm SHALL report the condition and block that environment's removal. Optional hook Job RBAC (`Role` and `RoleBinding` in `generic.hooksRbac.namespace`, default `kelm`) SHALL be rendered through `extraDeploy.hooksRbac` when `generic.hooksRbac.enabled` is `true`, relying on runtime Go startup validation rather than Helm-time `fail` assertions.

#### Scenario: A hook runs a generic command

- **GIVEN** hooks are enabled and a valid plan uses a container to write a diagnostic marker
- **WHEN** the environment expires
- **THEN** Kelm runs the declared command without requiring tool-specific labels or annotations

#### Scenario: Hook annotations are present with hooks disabled

- **GIVEN** an environment carries a hook annotation and the operator has not enabled hooks
- **WHEN** the environment expires
- **THEN** Kelm reports that hooks are disabled and starts neither a Job nor namespace deletion

#### Scenario: Enabling hooks RBAC renders Role and RoleBinding without Helm fail guards

- **GIVEN** the repackaged chart is rendered with `generic.hooksRbac.enabled=true`
- **WHEN** inspecting the rendered manifests
- **THEN** a `Role` and `RoleBinding` named `kelm-hook-controller` are rendered in namespace `kelm` granting `batch/jobs` `create` and `get` to the controller ServiceAccount

### Requirement: Removal expiry accounts for group activity

The system SHALL calculate the environment's removal expiry by adding the maximum removal TTL (using `DEFAULT_REMOVAL_TTL` for members that omit `kelm.riftonix.io/ttl.removal`) to the later of the latest namespace creation time and any present `kelm.riftonix.io/ttl.refreshed-at` (or deprecated `kelm.riftonix.io/updateTimestamp` fallback) in the environment, with or without hooks.

#### Scenario: An update extends the group lifetime

- **GIVEN** a member has a `kelm.riftonix.io/ttl.refreshed-at` (or deprecated `kelm.riftonix.io/updateTimestamp`) later than the latest creation time
- **WHEN** Kelm recalculates the timer before removal starts
- **THEN** it uses that refresh timestamp as the start of the group's removal TTL

#### Scenario: No member sets updateTimestamp

- **GIVEN** no member of the environment sets `kelm.riftonix.io/ttl.refreshed-at` or `kelm.riftonix.io/updateTimestamp`
- **WHEN** Kelm calculates the timer
- **THEN** it uses the latest namespace creation time as the start of the environment's removal TTL

### Requirement: Ordered hook phases within a removal attempt

The system SHALL run pre-removal steps in list order, attempt ordinary namespace deletion, and run post-removal steps in list order only after all target namespaces are gone. Independent environments SHALL NOT wait for one another's hooks. Within one controller process, a timer firing during an active attempt for the same group SHALL NOT start an overlapping callback.

#### Scenario: A second group expires during a hook

- **GIVEN** one environment is still executing a hook
- **WHEN** an independent environment expires
- **THEN** the second environment can proceed before the first finishes

#### Scenario: A target namespace is still terminating

- **GIVEN** a pre-removal phase has finished and a target namespace has not yet disappeared
- **WHEN** namespace deletion needs another attempt
- **THEN** no post-removal step starts in this attempt and the normal deletion retry can repeat pre-removal steps

#### Scenario: Resync rediscovers the same expired group

- **GIVEN** the group's removal callback is still running
- **WHEN** a resync timer fires for that group
- **THEN** it does not start a second removal attempt concurrently

#### Scenario: Partial deletion removes the only post-hook declaration

- **GIVEN** the only namespace declaring a post hook is gone and deletion of another member needs a retry
- **WHEN** resync rebuilds the group from the remaining namespaces before the retry runs
- **THEN** Kelm proceeds with deletion using their declarations and does not restore the missing post hook, even if the controller has not restarted

### Requirement: Bounded hook execution

The system SHALL execute each hook step as a Kubernetes Job in the `kelm` namespace outside the removal target. It SHALL wait for Job success or failure with a bounded execution deadline configured via `HOOKS_ACTIVE_DEADLINE` (default `1800s`, positive whole-second Go duration, validated fail-fast at startup) and use a single retry budget for each step. By default, a hook step has one initial attempt and up to three retries.

#### Scenario: A transient hook failure is retried

- **GIVEN** a hook exits unsuccessfully and its retry budget is not exhausted
- **WHEN** a retry succeeds before the execution deadline
- **THEN** Kelm advances to the next step without restarting the phase

#### Scenario: No execution deadline is configured

- **GIVEN** hooks are enabled and `HOOKS_ACTIVE_DEADLINE` is unset
- **WHEN** Kelm creates a hook Job
- **THEN** its `activeDeadlineSeconds` is `1800` for the entire Job, including retries

#### Scenario: Custom execution deadline is configured as a Go duration

- **GIVEN** hooks are enabled and `HOOKS_ACTIVE_DEADLINE` is `"40m"`
- **WHEN** Kelm creates a hook Job
- **THEN** its `activeDeadlineSeconds` is `2400` for the entire Job, including retries

#### Scenario: Invalid or sub-second execution deadline fails startup

- **GIVEN** `HOOKS_ACTIVE_DEADLINE` is `"1800"`, `"0s"`, `"-5s"`, `"500ms"`, or `"1500ms"`
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error

#### Scenario: Non-boolean HOOKS_ENABLED fails startup

- **GIVEN** `HOOKS_ENABLED` is set to `"yes"` or `"1"`
- **WHEN** the controller validates its configuration on startup
- **THEN** startup fails with a descriptive configuration error

#### Scenario: A Job does not finish in time

- **GIVEN** a Job remains pending or running beyond its configured execution deadline
- **WHEN** the Job reaches its failure condition
- **THEN** Kelm applies the continue-on-failure behavior for that phase

#### Scenario: A Job finishes

- **GIVEN** a hook Job has completed or failed
- **WHEN** Kelm records its outcome in memory and logs
- **THEN** the Job has a Kubernetes cleanup TTL of three days after completion

### Requirement: Continue after hook failure

The system SHALL provide one hook failure mode. After a failed or uncertain pre-removal outcome, Kelm SHALL log the outcome, skip remaining pre-removal steps, and continue to namespace deletion. After a failed or uncertain post-removal outcome, Kelm SHALL skip the remaining post-removal steps.

#### Scenario: Pre-removal fails

- **GIVEN** a pre-removal step exhausts its retry budget
- **WHEN** Kelm observes the terminal failure
- **THEN** Kelm logs the failure, skips the remaining pre-removal steps, and continues to namespace deletion

#### Scenario: Job creation has an ambiguous result

- **GIVEN** the API may have created the Job but did not confirm creation
- **WHEN** Kelm cannot establish the result
- **THEN** it logs an unknown outcome, does not look for or create another Job for that step in this attempt, and follows the phase failure behavior

#### Scenario: Job result is no longer available

- **GIVEN** an expected Job has disappeared before Kelm observed its terminal result
- **WHEN** Kelm cannot observe its result
- **THEN** Kelm logs an unknown outcome, does not repeat the step, skips the rest of that phase, and continues the removal according to the single failure mode

#### Scenario: Post-removal fails after the environment is gone

- **GIVEN** all target namespaces have disappeared
- **WHEN** a post-removal step exhausts its retry budget
- **THEN** Kelm logs the terminal failure and skips remaining post-removal steps; namespace deletion is already complete

### Requirement: Experimental restart behavior

The system SHALL keep per-removal progress only in memory. After a restart, Kelm SHALL build plans again from managed namespaces that still exist and SHALL NOT restore pending post-removal work after the target namespaces are gone. Hook commands SHALL be treated as potentially repeated after a restart.

#### Scenario: Controller restarts before namespace deletion

- **GIVEN** target namespaces still exist when Kelm restarts
- **WHEN** normal discovery finds the expired environment again
- **THEN** Kelm builds a new in-memory removal plan and can run previously completed hook steps again

#### Scenario: Controller restarts after namespace deletion

- **GIVEN** namespace deletion completed and post-removal steps were pending when Kelm stopped
- **WHEN** Kelm starts again
- **THEN** Kelm does not reconstruct or resume the pending post-removal plan

### Requirement: Restricted hook execution

The system SHALL require explicit operator enablement to run experimental hooks and SHALL use the fixed `kelm` namespace and a dedicated ServiceAccount. The hook annotation contract SHALL reject fields outside the supported step schema and SHALL NOT allow annotations to set the Job namespace, identity, or Pod security settings.

#### Scenario: A declaration attempts to override the runtime identity

- **GIVEN** a step includes a field such as `serviceAccountName` or `securityContext`
- **WHEN** Kelm validates the environment's removal plan
- **THEN** it rejects the plan and creates no Job
