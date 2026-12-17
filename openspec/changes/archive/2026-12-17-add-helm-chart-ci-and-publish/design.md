# Design: Add Helm Chart CI Verification, OCI Publication, and Version Alignment

## Context

`kelm` maintains one Go operator (`./cmd/kelm`, versioned in `internal/version/version.go`) and one standalone Helm chart (`deploy/helm`). Currently:
- `.github/workflows/ci.yaml` runs `scenarios/go-ci@v0.5.0` `verify-app` and gates branch protection on `ci-passed`.
- `.github/workflows/publish.yaml` triggers on `push` to `master` affecting `internal/version/version.go`, runs `verify-app`, and runs `scenarios/go-ci@v0.5.0` `publish` to push `ghcr.io/riftonix/kelm:<version>`, `ghcr.io/riftonix/kelm:latest`, Git tag `v<version>`, and GitHub Release binaries.
- `renovate.json` already contains a regex custom manager matching `# renovate: datasource=github-tags ... github.com/...` env pins in `.github/workflows/*.ya?ml`.

`riftonix/daggerverse#171` updates `scenarios/helm-ci` (`v1.5.0`) so `publish-chart` supports `--skip-git-tag` and OCI-aware idempotency (`modules/helm.is_already_published`), allowing a single `dagger call` per workflow job in `kelm`.

## Goals / Non-Goals

### Goals

- Add exactly one verification job (`verify-helm`) with one `dagger call` to `.github/workflows/ci.yaml`.
- Add exactly one publication job (`publish-helm`) with one `dagger call` to `.github/workflows/publish.yaml`.
- Keep one shared version and one Git tag (`v<version>`) for both the Go application and the Helm chart.
- Avoid image tag duplication in `deploy/helm/values.yaml` and prevent version drift between Go and Helm.

### Non-Goals

- Changing `scenarios/go-ci` invocation or Go release behavior.
- Adding `modules/git` target discovery or matrices to `kelm` (there is only one chart at `deploy/helm`).
- Moving version parity verification out of Go tests in this iteration (kept as a lightweight Go test first; can be extracted into a dedicated non-Go CI step later if desired).

## Decisions

### Decision 1: Publish OCI chart to `ghcr.io/riftonix/charts/kelm` (`--oci-url=ghcr.io/riftonix/charts`)

- `helm push` appends `/<Chart.name>` (`/kelm`) to `--oci-url`, so `--oci-url=ghcr.io/riftonix` would collide with the container image at `ghcr.io/riftonix/kelm:<version>`.
- Publishing under `ghcr.io/riftonix/helm-shared/charts` from `kelm` using `secrets.GITHUB_TOKEN` is unsuitable: GHCR binds new packages pushed with `kelm`'s `GITHUB_TOKEN` to `riftonix/kelm` (making a `helm-shared/...` path misleading) and rejects cross-repository writes (`403 Forbidden`) to packages linked to `helm-shared`.
- Using `--oci-url=ghcr.io/riftonix/charts` produces `oci://ghcr.io/riftonix/charts/kelm:<version>`, following the standard GHCR convention (`ghcr.io/<org>/charts/<app>`), working natively with `secrets.GITHUB_TOKEN` (`packages: write`) and binding the package directly to `riftonix/kelm`.

### Decision 2: Order `publish-helm` after `publish` (`needs: publish`) with `--skip-git-tag`

- `publish-helm` declares `needs: publish` so the chart is never published before the matching container image `ghcr.io/riftonix/kelm:<version>` and Git tag `v<version>` exist.
- Because `publish` (`go-ci`) owns creating and verifying `v<version>`, `publish-helm` invokes `scenarios/helm-ci@scenarios/helm-ci/v1.5.0` `publish-chart` with `--skip-git-tag` and no `--git-token`:
  ```bash
  dagger -m "$HELM_CI_SCENARIO" \
    call \
    --source=. \
    publish-chart \
    --chart-source=deploy/helm \
    --oci-url=ghcr.io/riftonix/charts \
    --skip-git-tag \
    --registry-address=ghcr.io \
    --registry-login="$GITHUB_ACTOR" \
    --registry-password=env://GITHUB_TOKEN
  ```
- Retrying a failed workflow run after `publish` succeeded is idempotent: `go-ci` reuses the existing tag/image on `HEAD`, and `helm-ci` pushes the missing chart (or returns `skipped` if it is already in GHCR).

### Decision 3: Single `verify-helm` job in `ci.yaml` gated by `ci-passed`

- Add `verify-helm` in `.github/workflows/ci.yaml`:
  ```bash
  dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart
  ```
- Update `ci-passed`:
  ```yaml
  needs: [verify, verify-helm]
  ```
  and verify both `needs.verify.result == success` and `needs.verify-helm.result == success`.
- `verify-chart` runs `helm dependency update` (no-op for standalone `deploy/helm`), `helm lint --strict`, `helm template`, and skips `helm-unittest` until `deploy/helm/tests/**/*_test.ya?ml` exists.

### Decision 4: Default `image.tag` to `.Chart.AppVersion`

- Change `deploy/helm/values.yaml` `image.tag` from `"0.2.2"` to `""`.
- Change `deploy/helm/templates/deployment.yaml` container image line from:
  ```yaml
  image: "{{ .Values.image.registry }}/{{ .Values.image.repository }}:{{ .Values.image.tag }}"
  ```
  to:
  ```yaml
  image: "{{ .Values.image.registry }}/{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}"
  ```
- Local `helm install kelm ./deploy/helm` still renders `ghcr.io/riftonix/kelm:<appVersion>`, explicit `--set image.tag=...` overrides continue to work identically, and Renovate no longer opens redundant post-release PRs for `deploy/helm/values.yaml`.

### Decision 5: Enforce `version.go` and `Chart.yaml` parity via Go test (initial phase)

- Add a focused unit test in `internal/version/version_test.go` that reads `../../deploy/helm/Chart.yaml` (using `runtime.Caller` or repo-relative path, matching standard Go test execution from the module root) and asserts:
  - `Chart.yaml` `version == version.Current`
  - `Chart.yaml` `appVersion == version.Current`
- Because `scenarios/go-ci` `verify-app` passes the full module root source tree to `go test ./...`, the test runs automatically in both local `go test ./...` and PR CI (`verify`).
- Trade-off acknowledged: checking `deploy/helm/Chart.yaml` from a Go test crosses the Go/Helm boundary; this is accepted as a pragmatic initial guard and can be moved into a standalone CI step later without changing release semantics.

## Risks / Trade-offs

- **Forgetting to update `deploy/helm/Chart.yaml` in a release PR:** Caught immediately on the PR by the Go version-parity test before merge.
- **First publication of current version `0.2.2`:** Since `0.2.2` is already released for Go, the first Helm chart published automatically by `publish.yaml` will be the next version bump in `internal/version/version.go` (e.g., `0.2.3` or `0.3.0`).
- **Workflow dependency on `scenarios/helm-ci/v1.5.0`:** Implementation PR in `kelm` MUST wait until `scenarios/helm-ci/v1.5.0` is tagged in `riftonix/daggerverse`.
