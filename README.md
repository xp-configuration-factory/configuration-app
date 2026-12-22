# App Configuration

This repository contains an Upbound project, tailored for users establishing their initial control plane with [Upbound](https://cloud.upbound.io). This configuration deploys a fully managed Ghost blog application as an example of how to deploy apps.

## Overview

The core components of a custom API in [Upbound Project](https://docs.upbound.io/learn/control-plane-project/) include:

- **CompositeResourceDefinition (XRD):** Defines the API's structure.
- **Composition(s):** Configures the Functions Pipeline
- **Embedded Function(s):** Encapsulates the Composition logic and implementation within a self-contained, reusable unit

In this specific configuration, the API contains:

- **an [App](/apis/apps/definition.yaml) custom resource type.**
- **Composition:** Configured in [/apis/apps/composition.yaml](/apis/apps/composition.yaml), it provisions a Ghost blog deployment with helm and resources.
- **Embedded Function:** The Composition logic is encapsulated within [embedded function](/functions/app/fn.go)

## Deployment

- Execute `up project run`
- Alternatively, install the Configuration from the [Upbound Marketplace](https://marketplace.upbound.io/configurations/upbound/configuration-app)
- Check [examples](/examples/) for example XR(Composite Resource)

## Deletion ordering

An Ingress (if enabled) owns a cloud load balancer that its controller, e.g. the AWS Load Balancer Controller, deletes behind a finalizer. Label the App `platform.upbound.io/deletion-ordering: enabled` to have deleting the App wait until the Ingress is gone, also with `helm.wait: false`. The composition then adds an observe-only `Object` on the Ingress, through the cluster's kubernetes `ProviderConfig` (same name as `providerConfigName`; [configuration-aws-eks](https://github.com/upbound/configuration-aws-eks) creates both and keeps the cluster until they're unused), and keeps the Release until it is gone.

The label also keeps the cluster until the chart's persistent volume is deleted. Helm deletes the PVC, but the CSI driver deletes the volume (e.g. an EBS volume) only once the pod is gone and the volume detached. An observe-only `Object` on the PVC finds its PersistentVolume, and a gate on that PV (`Observe`, `Delete`) makes deleting the App wait until the volume is deleted. The App is ready once the PVC is bound. The CSI driver must outlive the gate too, so the cluster's composition has to keep it while its ProviderConfigs are in use.

## Testing

The configuration can be tested using:

- `up composition render --xrd=apis/apps/definition.yaml apis/apps/composition.yaml examples/app/app-xr.yaml` to render the composition
- `up test run tests/*` to run composition tests in `tests/test-app/`
- `up test run tests/* --e2e` to run end-to-end tests in `tests/e2etest-app/`

## Next steps

This repository serves as a foundational step. To enhance the configuration, consider:

1. create new API definitions in this same repo
2. editing the existing API definition to your needs

To learn more about how to build APIs for your managed control planes in Upbound, read the guide on [Upbound's docs](https://docs.upbound.io/).
