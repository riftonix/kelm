# Environment Job Hooks Design

## Glossary and References

### References

- [Kelm TTL and environment grouping](../../../docs/explanation/ttl-and-env-grouping.md)
- [Kubernetes Job execution and cleanup](https://kubernetes.io/docs/concepts/workloads/controllers/job/)
- [Zarf v1.0.1 release workflow](https://github.com/zarf-dev/zarf/blob/v1.0.1/.github/workflows/release.yml) and [agent image definition](https://github.com/zarf-dev/zarf/blob/v1.0.1/Dockerfile)

## Context

`internal/app/kelm.go` launches a goroutine for each expiration timer. The timer calls removal directly, so separate environments can be removed at the same time. Watch events recalculate timers, and resync reconstructs them from a namespace listing. The in-memory deletion markers only suppress watch events and cannot resume a removal after a restart. `internal/pkg/k8s/k8s.go` deletes namespaces one at a time and waits for them to disappear, with a finalizer-removal fallback. Kelm has a typed Kubernetes client but no helper for creating and observing hook Jobs. The current Zarf ClusterRole lacks `create` on `jobs`.

## Goals / Non-Goals

### Goals

- Reuse the expiry callback and namespace deletion helper. Limit hook sequencing to one callback invocation.

### Non-Goals

- Add persistent removal records, cross-restart progress recovery, a generic manifest runner, or a multi-replica controller protocol in the experimental release.

## Architecture and Component Boundaries

### Dependencies and Data Flows

```text
Namespace watch / resync --> timer per environment --> makeDeleteCallback
                                                       pre Jobs --> namespace deletion --> post Jobs
```

`getEnvs` already aggregates the maximum creation time, update timestamp and removal TTL. Pass `timer.GetMaxTime(rawEnv.CreationTimestamp, rawEnv.UpdateTimestamp)` as the base for the removal `timer.GetDuration` call. Keep watch and resync scheduling independent per group.

`resyncCountdowns` can start an expired timer while the original callback is still running. Atomically mark the environment name busy on callback entry and clear it on return. This guard holds no phase or retry history and does not serialize unrelated groups. Keep the existing watch-event suppression during deletion.

## Component Changes

### Environment assembly and removal callback

Collect hook annotations from all managed members and validate them before selecting the removal route; dropping a member with invalid hook data would allow partial deletion. Treat the presence of either annotation as routing information. Compare decoded phase lists for equality, preserving step order and normalizing omitted and empty arguments to the same value.

Remove the built-in Zarf route, package state and metadata handling, and `internal/pkg/zarf`. Remove `ZARF_ENABLED` and `ZARF_NAMESPACE`, Helm's `zarf` settings, and the Zarf-specific controller role and bindings. Tidy the Go module graph after removing the Zarf SDK and dependencies used only by that integration. The namespace deletion path needs no knowledge of the commands a hook runs.

### Kubernetes client and Helm chart

Add typed Job create/get operations to run a step. Between the two hook phases call `ForceDeleteNamespaces` with the existing names, timeouts and finalizer fallback. On `hasFailedDeletions`, use `scheduleRetry` and return before post hooks. A retry uses the normal callback from the beginning; it does not resume a saved step. An already absent target counts as gone.

Render one controller replica with `Recreate`. Keep ordinary namespace-controller access. When hooks are enabled, bind a Role for creating and getting Jobs in `kelm` to the controller ServiceAccount; hook Pods use a separate, operator-provided ServiceAccount in `kelm`. Keep `kelm` in an internal variable, with no namespace setting. While enabled, reject a hooked group containing `kelm` before filtering targets; exclude `kelm` from ordinary deletion too.

## Technical Contracts

### External Integrations

CI renders hook objects into annotation strings and writes a concrete image tag or digest and concrete command arguments when deploying the environment. For Zarf, `ghcr.io/zarf-dev/zarf/agent:v1.0.1` has a published manifest and contains `/zarf`; the image defaults to running the agent, so specify `command: ["/zarf"]`. Select the tag from the deployment's `ZARF_VERSION` or resolve it to a digest at deploy time. The published image is distroless; use a compatible runner image if package removal actions need a shell or other utilities.

Zarf v1.0.1 supports `zarf package remove <package-name> --confirm` and `zarf tools registry prune --confirm`. Add `--namespace` to removal only when the package was deployed with that override. The CI owning the package also owns retry-safe and repeat-safe command behavior. If an already removed package should count as success and the selected CLI returns an error for it, use a version-specific wrapper that recognizes that condition. Kelm interprets the Job result without parsing Zarf output.

### Internal Contracts

Expose `hooks.enabled` (default `false`), `hooks.serviceAccountName`, `hooks.retries` (default `3`) and `hooks.activeDeadlineSeconds` (default `1800`). Map them to `HOOKS_ENABLED`, `HOOKS_SERVICE_ACCOUNT_NAME`, `HOOKS_RETRIES` and `HOOKS_ACTIVE_DEADLINE_SECONDS`. Use the same 1800-second default when the controller environment variable is absent. When enabled, validate the separate runner identity, nonnegative retry count and positive deadline at startup. `RETRY_DELAY` applies to namespace deletion. There is no namespace or failure-policy setting.

### Configuration Example

Helm values for an installation that runs experimental hooks with the existing `zarf-cleanup` ServiceAccount:

```yaml
hooks:
  enabled: true
  serviceAccountName: zarf-cleanup
  retries: 3
  activeDeadlineSeconds: 1800 # Optional; the default covers one Job including retries.
```

The following is the annotation fragment CI adds to an already managed namespace for `preview-123`. The commands run at the TTL removal hook points. The image version is resolved from `ZARF_VERSION` at deployment time, and `preview-123` is the deployed package name.

```yaml
metadata:
  annotations:
    kelm.riftonix.io/hooks.pre: |
      - name: zarf-remove
        image: ghcr.io/zarf-dev/zarf/agent:v1.0.1
        command: ["/zarf"]
        args: ["package", "remove", "preview-123", "--confirm"]
    kelm.riftonix.io/hooks.post: |
      - name: zarf-prune
        image: ghcr.io/zarf-dev/zarf/agent:v1.0.1
        command: ["/zarf"]
        args: ["tools", "registry", "prune", "--confirm"]
```

Omit both annotations for environments that do not need hooks. The example uses Zarf as the hook payload; Kelm accepts the same step structure for other commands.

## Error Handling

### Retry and Recovery

Submit one Job using Kubernetes `generateName`, `restartPolicy: Never`, the configured `backoffLimit` and `activeDeadlineSeconds`, and `ttlSecondsAfterFinished: 259200`. Poll the returned name for `Complete=True` or `Failed=True` with a bounded context. The Job controller handles Pod retries. If creation fails, its result is ambiguous, or the Job's outcome cannot be read, log the reason and skip the rest of the phase. Do not search for an existing Job or submit a replacement within that attempt. An unobserved Job can still run while deletion proceeds.

### Logging and Diagnostics

Record terminal and uncertain outcomes in structured error logs. Include the environment, phase, step, Job identity when known, and reason. Do not log the full annotation body or command arguments. Keep hook execution logs with the Job Pods until Kubernetes cleans them up, subject to cluster log retention.

## Decisions

### Decision: Use a restricted hook schema and an operator-owned runner

Kubernetes annotations only store strings, so YAML lists let CI author structured objects without adding a separate configuration API. Accept only the step fields in the spec. A full `JobSpec` would let annotation authors control identity and security settings. Even with a limited schema, image and command are executable content: enable hooks only where cluster policy restricts changes to these two annotations, including on namespace creation, to trusted deployment identities. Document this deployment prerequisite and use the cluster's admission controls rather than adding a new admission component to Kelm.

### Decision: Accept best-effort experimental execution without durable state

Persistent removal records would provide stronger recovery, but they add a data lifecycle, recovery indexes, and manual resolution workflows. The experimental release keeps only in-memory progress and relies on the Job controller for retries of already created Jobs. This deliberately accepts repeated pre-removal hooks after restart and loss of pending post-removal hooks after namespace deletion. Hook commands must tolerate both limitations.

### Decision: Always continue to namespace deletion

A single continue-on-failure mode avoids persistent failure suppression and operator-controlled retry workflows. A failed pre-removal hook skips the remaining pre-removal steps and does not keep the environment alive. Configuration errors remain different: malformed, conflicting, or disabled hook declarations block removal before any hook starts.

## Risks / Trade-offs

- A namespace deletion retry or controller restart can repeat pre hooks. Hook commands must tolerate repetition. Ordinary deletion and finalization target namespace names; reusing a name during cleanup can affect its replacement.
- A pending post hook is lost if its target group is gone at restart, or if resync replaces a scheduled retry after partial deletion and no remaining member declares that hook. The latter needs no restart. Neither case prevents deletion of the remaining namespaces.
- A failed pre-removal hook can leave package resources behind when namespace deletion proceeds. The failure remains visible in Kelm logs and the retained Job, but it does not block cleanup.
- Separate groups can prune the registry concurrently with each other and with deployments. Use a pruning hook only if the registry workflow tolerates this overlap.

## Migration Plan

### Rollout

Kelm 0.2.0 requires a fresh installation. Document that in-place `helm upgrade` from the previous operator is unsupported. In a Zarf-enabled installation the old ClusterRoleBinding refers to the Zarf role; Kubernetes does not allow changing its `roleRef` in place.

1. Finish any cleanup that needs the old operator, then uninstall the old operator release. Keep the managed environment namespaces. Kelm does not process expirations during the installation gap.
2. Before starting 0.2.0, add hooks to existing environments that still need package cleanup. Match commands and images to the deployed packages, remove retired Zarf settings, and configure the runner if hooks are needed.
3. Install Kelm 0.2.0 as a new release. On discovery, expired environments without hook annotations receive ordinary namespace deletion. Annotated environments require `hooks.enabled: true`.

### Rollback

Stop emitting new annotations and account for running Jobs before disabling hooks or downgrading. Existing Jobs continue independently and are not managed after their in-memory removal is lost. Remove hook annotations or restore a verified legacy-compatible cleanup path for environments that still carry them before starting an older controller; it does not understand the hook contract.

## Verification

Use a fake Kubernetes client to exercise the actual callback: inspect submitted Job specs, simulate terminal conditions and API errors, and check the order of Job and namespace actions. The fake does not run Pods or enforce Job deadlines. Render the Helm chart locally with hooks disabled and enabled, and run `go test ./...` during implementation. No live cluster fixture is part of this change.
