# Tasks

## 1. Relocate Helm Chart to `deploy/helm/`

- [x] 1.1 Move `helm/` to `deploy/helm/` and update `deploy/helm/Chart.yaml` (`version: 0.2.2`, `appVersion: 0.2.2`, and Kelm-specific `description`) to match `internal/version/version.go` and `deploy/helm/values.yaml`. Verify by running `helm template kelm ./deploy/helm` and `helm template kelm ./deploy/helm --namespace kelm --set hooks.enabled=true --set hooks.serviceAccountName=zarf-cleanup`, confirming both render cleanly with `image: ghcr.io/riftonix/kelm:0.2.2`, `replicas: 1`, `Recreate`, and expected RBAC, while `helm/` no longer exists and `test/helm/` remains untouched.
- [x] 1.2 Remove the `common` library chart dependency (`dependencies` in `deploy/helm/Chart.yaml`, `deploy/helm/Chart.lock`, `deploy/helm/charts/`, and `deploy/helm/templates/resources.yaml`) and replace it with self-contained `deploy/helm/templates/_helpers.tpl`, `serviceaccount.yaml`, and `deployment.yaml` (updating `clusterrolebinding.yaml` and `hooks-rbac.yaml` to use `kelm.serviceAccountName`). Verify with `helm lint ./deploy/helm`, default and hooks-enabled `helm template` renders, and hook ServiceAccount validation errors.

## 2. Remove Obsolete Artifacts

- [x] 2.1 Delete the stale packaged chart archive `kelm-0.1.2.tgz` from the repository root and the obsolete `Makefile` (`ko` build and release targets superseded by Dagger workflows in `.github/workflows/`). Verify both files are removed and no active workflow or doc references `Makefile`, `make build`, `make release`, or `kelm-0.1.2.tgz`.

## 3. Update Documentation

- [x] 3.1 Update `./helm` paths to `./deploy/helm` in `README.md`, `docs/tutorials/getting-started.md`, and `docs/how-to/deploy-with-helm.md`, and align default image tag references (`0.2.0` -> `0.2.2`) in `docs/how-to/deploy-with-helm.md` and `docs/reference/helm-values.md` while preserving historical `Migrate to 0.2.0` sections. Verify with a repository grep that no stale `./helm` install/upgrade commands remain in `README.md` or `docs/` and all doc links resolve.

## 4. Verification

- [x] 4.1 Run `go test ./...` and confirm all Go tests pass alongside clean local Helm renders for default and hooks-enabled configurations from `./deploy/helm`.

## Estimated file impact

Paths are relative to the repository root.

| Step | Expected files | Estimated lines |
| --- | --- | --- |
| 1.1 | Move `helm/*` -> `deploy/helm/*`; edit `deploy/helm/Chart.yaml` | 1 line changed + directory move |
| 1.2 | New `deploy/helm/templates/{_helpers.tpl,serviceaccount.yaml,deployment.yaml}`; edit `Chart.yaml`, `clusterrolebinding.yaml`, `hooks-rbac.yaml`; delete `Chart.lock`, `charts/`, `templates/resources.yaml` | ~120 YAML/tmpl + dependency removed |
| 2.1 | Delete `kelm-0.1.2.tgz` and `Makefile` | 22 lines removed + binary archive deleted |
| 3.1 | `README.md`, `docs/tutorials/getting-started.md`, `docs/how-to/deploy-with-helm.md`, `docs/reference/helm-values.md` | 10-20 Markdown |
| 4.1 | No additional files | 0 |
