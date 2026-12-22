# Development Guide

## Prerequisites

- Go (version in `go.mod`)
- Docker
- [Kind](https://kind.sigs.k8s.io/)
- kubectl

The repository ships a [Dev Container](https://code.visualstudio.com/docs/devcontainers/containers) in `.devcontainer/` with all of these tools and Docker-in-Docker preinstalled.

Other tools (controller-gen, kustomize, envtest, golangci-lint, helm) are downloaded into `./bin` by `make` on first use.

## Code Generation

After editing `api/**/*_types.go` or kubebuilder markers:

```sh
make manifests  # CRDs, RBAC and webhook configurations
make generate   # DeepCopy methods
```

## Lint and Unit Tests

```sh
make lint       # or: make lint-fix
make test       # envtest: real kube-apiserver and etcd, no cluster needed
make helm-test  # lint the chart and run its unit tests
```

## Running in a Local Cluster

The pod mutating webhook is the core of the project, so it is tested in-cluster. cert-manager issues the webhook certificates.

1. Create a Kind cluster and install cert-manager:

    ```sh
    kind create cluster
    kubectl apply -f https://github.com/cert-manager/cert-manager/releases/latest/download/cert-manager.yaml
    kubectl wait -n cert-manager --for=condition=Available deployment --all --timeout=300s
    ```

2. Build the image and load it into Kind:

    ```sh
    export IMG=kubedns-shepherd:dev
    make docker-build IMG=$IMG
    kind load docker-image $IMG
    ```

3. Deploy with Kustomize or Helm:

    ```sh
    make deploy IMG=$IMG        # Kustomize (config/default)
    # or
    make helm-deploy IMG=$IMG   # Helm (chart/)
    ```

4. Apply a sample DNSClass and check the logs:

    ```sh
    kubectl apply -f config/samples/config_v1alpha1_dnsclass.yaml
    kubectl logs -n kubedns-shepherd-system deployment/kubedns-shepherd-controller-manager -c manager -f
    ```

After a code change, repeat step 2 and restart the deployment:

```sh
kubectl rollout restart -n kubedns-shepherd-system deployment/kubedns-shepherd-controller-manager
```

Clean up with `make undeploy` (or `make helm-uninstall`) and `kind delete cluster`.

## End-to-End Tests

```sh
make test-e2e
```

This creates a dedicated Kind cluster (`kubedns-shepherd-test-e2e`), installs cert-manager if missing, runs the suite in `test/e2e/` and deletes the cluster afterwards. Never point it at a real cluster.

*NOTE*: Run `make help` for more information on all potential `make` targets
