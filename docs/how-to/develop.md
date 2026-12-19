# Run Checks and Build with Buildpacks

Run these commands from the repository root with [Dagger](https://docs.dagger.io/) installed. See the [CI workflow](../../.github/workflows/ci.yaml) for the versions used in CI.

## Run Checks

Check Go formatting with `gofmt`, run `go test ./...`, and compile the operator:

```sh
dagger -m github.com/riftonix/daggerverse/scenarios/go-ci@scenarios/go-ci/v0.5.0 \
  call --source=. verify-app --package=./cmd/kelm
```

To lint and render the Helm chart, run the [chart verification command](deploy-with-helm.md#install-with-defaults).

## Build the Container Image

Build the operator image locally with Cloud Native Buildpacks and print its entrypoint:

```sh
dagger -m github.com/riftonix/daggerverse/scenarios/go-ci@scenarios/go-ci/v0.5.0 \
  call --source=. build-image --package=./cmd/kelm entrypoint
```
