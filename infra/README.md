# Infrastructure of the game

What the game needs to run, on a workstation and in production. The servers, the cluster,
monitoring, delivery and Jenkins are in
[`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra), which reads the
files in `deploy/` from the release it deploys.

| Directory | Holds |
| --- | --- |
| [`deploy/base/`](deploy/base) | The game's [Kubernetes files](../docs/developer/tooling-guide.md#deployment-code) |
| [`deploy/overlays/local/`](deploy/overlays/local) | What differs on Kind |
| [`deploy/agent-vm/`](deploy/agent-vm) | [Settings](../docs/architecture/configuration.md#change-a-setting) and supported CLI versions of the production CLI worker |
| [`deploy/policy/kubernetes/`](deploy/policy/kubernetes) | Rules that the rendered workloads must meet |
| [`deploy/kind.yaml`](deploy/kind.yaml) | The local cluster |
| [`local/`](local) | [What the game needs around it on Kind](local/cluster/kustomization.yaml), and standalone PostgreSQL with optional Redis and DBHub; [local setup](../docs/developer/local-setup.md) |
| [`jenkins/`](jenkins) | The pipeline of the on-demand [assurance job](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#assurance-job) |
