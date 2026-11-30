# Tasks

## 1. Hook declarations and removal routing

- [x] 1.1 Decode both annotations at group level. Test ordered steps, single-member and identical declarations, duplicate names, malformed or unknown fields and conflicting members without partial deletion.
- [x] 1.2 Select the route after group assembly. Test `HOOKS_ENABLED=false` by default, annotated groups blocked when disabled, protection of `kelm`, and ordinary deletion without annotations even with legacy Zarf metadata. With hooks enabled, verify an omitted deadline gives the Job 1800 seconds, a positive override is honored, and a nonpositive override is rejected.
- [x] 1.3 Remove the built-in Zarf cleanup, metadata parsing, configuration, and obsolete tests. Tidy `go.mod` and `go.sum`; verify the Kelm module graph no longer contains the Zarf SDK or modules used only by it, and run the controller unit tests.

## 2. TTL and removal callback

- [x] 2.1 Calculate removal expiry from the later of the group's latest creation and update timestamps plus its maximum removal TTL. Test both timestamp orderings across group members using the existing timer helpers.
- [x] 2.2 Run ordered phases around `ForceDeleteNamespaces` in `makeDeleteCallback`. Exercise the callback with a fake client: verify Job fields and terminal conditions, phase skipping after failure or an ambiguous API response, post only after all targets are gone, and pre repetition on deletion retry. Verify resync cannot start an overlapping callback for the same group while another group can proceed.
  Test resync between partial deletion and retry: if the only post-hook declaration disappeared, delete the remaining targets without recreating that hook.

## 3. Chart and documentation

- [x] 3.1 Render the controller chart locally with default values and with hooks enabled. Verify env settings, one replica and `Recreate`, controller Job RBAC only when enabled in `kelm`, a distinct runner ServiceAccount, ordinary namespace-controller access, and removal of Zarf settings and RBAC.
  Align the controller version, chart `version` and `appVersion`, and default image tag with 0.2.0; verify the default render uses that image and the 1800-second deadline.
- [x] 3.2 Document experimental status, annotations, defaults, trusted writers, phase ordering and failure diagnostics, concurrent groups, name reuse, and hook loss on resync or restart. Verify the README and Helm deployment guide state that migration requires uninstalling the old operator before installing 0.2.0 and explain how to preserve Zarf cleanup for existing environments. Check indexes, links and examples.

## 4. Integration verification

- [x] 4.1 Run `go test ./...` including the callback tests above. No live cluster run or E2E fixture.

## Estimated file impact

Paths are relative to the repository root. New filenames and line counts are planning estimates, not acceptance criteria. Counts describe additions or edits unless marked as deletions; dependency-file churn is excluded.

| Step | Expected files | Estimated lines |
| --- | --- | --- |
| 1.1 | `internal/app/envs.go`, `internal/app/envs_test.go`, new `internal/app/hooks.go` and `internal/app/hooks_test.go`, `go.mod` for the YAML decoder | 100-150 Go + 150-220 tests |
| 1.2 | `internal/app/kelm.go`, `internal/app/envs.go` and their tests; new `internal/app/config.go` and `internal/app/config_test.go` | 50-80 Go + 50-80 tests |
| 1.3 | Delete `internal/pkg/zarf/zarf.go`; remove Zarf paths and tests from `internal/app/{kelm,envs}.go` and their test files; tidy `go.mod` and `go.sum` | 250-400 Go lines removed, including obsolete tests; dependency delta known after tidy |
| 2.1 | `internal/app/envs.go`, `internal/app/envs_test.go`; reuse `timer.GetMaxTime` and `timer.GetDuration` | 1-5 Go + 40-70 tests |
| 2.2 | `internal/app/kelm.go` and its tests; new `internal/app/hook_jobs.go`, `internal/app/hook_jobs_test.go`, `internal/pkg/k8s/jobs.go`, `internal/pkg/k8s/jobs_test.go` | 160-260 Go + 200-320 tests |
| 3.1 | `internal/version/version.go`, `helm/Chart.yaml`, `helm/values.yaml`, `helm/templates/resources.yaml`, `helm/templates/clusterrolebinding.yaml`; new `helm/templates/hooks-rbac.yaml`; delete `helm/templates/clusterrole.yaml`; use value overrides to test rendering | 1 Go + 70-120 YAML, plus obsolete RBAC removed |
| 3.2 | `README.md`, `docs/README.md`, `docs/reference/{labels-and-annotations,helm-values,environment-variables}.md`, `docs/how-to/{configure-managed-namespaces,deploy-with-helm}.md`, `docs/explanation/{architecture,ttl-and-env-grouping}.md`; replace `docs/explanation/zarf-integration.md` with `docs/explanation/removal-hooks.md` | 180-280 Markdown |
| 4.1 | No additional files | 0 |
