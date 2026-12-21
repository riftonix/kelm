## MODIFIED Requirements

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

### Requirement: Removal expiry accounts for group activity

The system SHALL calculate the environment's removal expiry by adding the maximum removal TTL (using `DEFAULT_REMOVAL_TTL` for members that omit `kelm.riftonix.io/ttl.removal`) to the later of the latest namespace creation time and any present `kelm.riftonix.io/updateTimestamp` in the environment, with or without hooks.

#### Scenario: An update extends the group lifetime

- **GIVEN** a member has a later update timestamp than the latest creation time
- **WHEN** Kelm recalculates the timer before removal starts
- **THEN** it uses that update timestamp as the start of the group's removal TTL

#### Scenario: No member sets updateTimestamp

- **GIVEN** no member of the environment sets `kelm.riftonix.io/updateTimestamp`
- **WHEN** Kelm calculates the timer
- **THEN** it uses the latest namespace creation time as the start of the environment's removal TTL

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
