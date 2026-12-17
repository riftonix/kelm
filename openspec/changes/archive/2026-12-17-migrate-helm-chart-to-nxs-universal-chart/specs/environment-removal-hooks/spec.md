## MODIFIED Requirements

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
