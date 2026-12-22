# Build, Test and Deploy Kelm Locally

Run the commands from the repository root.

## Check and Build with Go

Use the Go toolchain specified in [go.mod](../../go.mod). `gofmt -l` lists files that need formatting. A clean run prints nothing.

```sh
gofmt -l cmd internal
go vet ./...
go test ./...
go build -o ./kelm ./cmd/kelm
```

## Build the Container Image

With Docker running, use the [Buildpacks CLI](https://buildpacks.io/docs/for-platform-operators/how-to/integrate-ci/pack/) to build directly from source. A fresh tag lets Helm detect each rebuild.

```sh
tag="dev-$(date +%s)"
pack build "kelm:$tag" --builder paketobuildpacks/builder-jammy-base \
  --env BP_GO_TARGETS=./cmd/kelm
```

## Deploy to a Local Cluster

Use a disposable cluster: Kelm can delete managed namespaces across the cluster. This example uses an existing [kind](https://kind.sigs.k8s.io/) cluster named `kelm`. Run it in the same shell as the build.

```sh
kind load docker-image "kelm:$tag" --name kelm
helm upgrade --install kelm oci://ghcr.io/riftonix/charts/kelm \
  --kube-context kind-kelm --namespace kelm --create-namespace --wait \
  -f deploy/helm/values.yaml \
  --set-string deployments.controller.containers.kelm.image=kelm \
  --set-string deployments.controller.containers.kelm.imageTag="$tag" \
  --set defaultImagePullPolicy=Never
kubectl --context kind-kelm --namespace kelm rollout status deployment/kelm-controller
```

Helm uses the latest stable Kelm chart with local [values](../reference/helm-values.md). Omit `-f deploy/helm/values.yaml` for chart defaults or pass your own file. To test only the values with the published image, skip the build and `kind load`, then omit all three `--set*` flags.

## Run the CI Checks with Dagger

Use the [Dagger](https://docs.dagger.io/) module from the [CI workflow](../../.github/workflows/ci.yaml). `verify-app` checks formatting, runs tests and compiles Kelm. `build-image` builds the image and `entrypoint` prints its launch command.

```sh
GO_CI_SCENARIO=$(awk '$1 == "GO_CI_SCENARIO:" {print $2}' .github/workflows/ci.yaml)
dagger api call -m "$GO_CI_SCENARIO" --source=. verify-app --package=./cmd/kelm
dagger api call -m "$GO_CI_SCENARIO" --source=. build-image --package=./cmd/kelm entrypoint
```

For local chart changes, follow the [Helm overlay verification instructions](deploy-with-helm.md#install-with-defaults).
