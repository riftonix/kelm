## 1. Helm Chart Image Tag Fallback

- [x] 1.1 Set `image.tag: ""` in `deploy/helm/values.yaml`.
- [x] 1.2 Update `deploy/helm/templates/deployment.yaml` to render `{{ .Values.image.tag | default .Chart.AppVersion }}`.
- [x] 1.3 Verify `helm lint --strict ./deploy/helm` and `helm template` with both default values and `--set image.tag=custom`.

## 2. Go and Helm Version Parity Test

- [x] 2.1 Add `internal/version/version_test.go` asserting that `version.Current` equals `version` and `appVersion` in `deploy/helm/Chart.yaml`.
- [x] 2.2 Run `go test ./...` to confirm the version parity test passes.

## 3. GitHub Actions Integration (after `scenarios/helm-ci/v1.5.0` release)

- [x] 3.1 Add `HELM_CI_SCENARIO: github.com/riftonix/daggerverse/scenarios/helm-ci@scenarios/helm-ci/v1.5.0` (with `# renovate:` annotation) and the `verify-helm` job (`dagger -m "$HELM_CI_SCENARIO" call --source=deploy/helm verify-chart`) to `.github/workflows/ci.yaml`, and add `verify-helm` to `ci-passed`.
- [x] 3.2 Add `HELM_CI_SCENARIO` (with `# renovate:` annotation) and the `publish-helm` job (`needs: publish`, single `dagger call ... publish-chart --chart-source=deploy/helm --oci-url=ghcr.io/riftonix/charts --skip-git-tag ...`) to `.github/workflows/publish.yaml`.

## 4. Documentation and Archive

- [x] 4.1 Update `docs/reference/helm-values.md`, `docs/how-to/deploy-with-helm.md`, and `README.md` to reflect `image.tag` defaulting to `Chart.appVersion` and OCI installation via `oci://ghcr.io/riftonix/charts/kelm`.
- [x] 4.2 Archive this OpenSpec change into `openspec/specs/helm-chart-ci-and-release/spec.md`.
