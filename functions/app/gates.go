package main

import (
	"strings"

	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"k8s.io/utils/ptr"

	kubernetesv1alpha1 "dev.upbound.io/models/io/crossplane/m/kubernetes/v1alpha1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
)

// The composition resource names of the teardown gates.
const (
	keyIngressGate      = "ingressGate"
	keyUsageIngressGate = "usageReleaseByIngressGate"
	keyVolumeClaim      = "volumeClaim"
	keyVolumeGate       = "volumeGate"
)

// deletionOrderingLabel opts an App in to the teardown gates.
const deletionOrderingLabel = "platform.upbound.io/deletion-ordering"

// gates composes the teardown gates, which make deleting the App wait until
// the cloud resources behind the chart are gone.
//
// Ingress gate: an Ingress owns cloud load balancers and security groups (e.g.
// an ALB of the AWS Load Balancer Controller), which its controller removes
// before it lets the Ingress go (finalizer). Helm doesn't wait for that unless
// `wait` is set. The gate only observes the Ingress, but deleting the gate
// deletes it and waits until it is gone. It uses the cluster's kubernetes
// ProviderConfig, so a cluster that waits for its ProviderConfigs
// (configuration-aws-eks) outlives the load balancer, and a Usage keeps the
// Release until then, so whatever guards on the Release (e.g. the controller)
// does too.
//
// Volume gate: helm uninstall deletes the chart's PVC, but the CSI driver
// deletes its volume only after the pod is gone and the volume detached; if the
// cluster goes first, the volume is left behind. An observe-only Object reads
// the PV's name from the PVC. Deleting the gate on the PV deletes it and waits
// until the driver has deleted the volume (reclaimPolicy Delete, honoured on PV
// deletion since Kubernetes 1.31), so the cluster's ProviderConfig stays in use
// until then. No Usage on the Release: the PV can't go before helm deletes the
// PVC. The CSI driver must outlive the gate too (its cluster's composition has
// to keep it while the ProviderConfig is in use).
func gates(p *parameters, observed map[resource.Name]resource.ObservedComposed) (map[resource.Name]any, map[resource.Name]bool) {
	out := map[resource.Name]any{}
	ready := map[resource.Name]bool{}

	deletionOrdering := p.labels[deletionOrderingLabel] == "enabled"
	fullname := p.fullname(observed[keyHelmRelease].Resource)
	canDelete := slicesContainsAny(p.managementPolicies, "*", "Delete")
	policies := func(deletes bool) *[]kubernetesv1alpha1.ObjectSpecManagementPoliciesItem {
		if deletes && canDelete {
			return &[]kubernetesv1alpha1.ObjectSpecManagementPoliciesItem{
				kubernetesv1alpha1.ObjectSpecManagementPoliciesItemObjectSpecManagementPoliciesItemObserve,
				kubernetesv1alpha1.ObjectSpecManagementPoliciesItemObjectSpecManagementPoliciesItemDelete,
			}
		}
		return &[]kubernetesv1alpha1.ObjectSpecManagementPoliciesItem{
			kubernetesv1alpha1.ObjectSpecManagementPoliciesItemObjectSpecManagementPoliciesItemObserve,
		}
	}
	object := func(deletes bool, watch *bool, manifest map[string]any) *kubernetesv1alpha1.Object {
		return &kubernetesv1alpha1.Object{
			APIVersion: ptr.To(kubernetesv1alpha1.ObjectAPIVersionkubernetesMCrossplaneIoV1Alpha1),
			Kind:       ptr.To(kubernetesv1alpha1.ObjectKindObject),
			Metadata:   &metav1.ObjectMeta{},
			Spec: &kubernetesv1alpha1.ObjectSpec{
				ManagementPolicies: policies(deletes),
				Watch:              watch,
				ForProvider:        &kubernetesv1alpha1.ObjectSpecForProvider{Manifest: &manifest},
				ProviderConfigRef: &kubernetesv1alpha1.ObjectSpecProviderConfigRef{
					Kind: ptr.To("ProviderConfig"),
					Name: p.providerConfigName,
				},
			},
		}
	}

	// Kept once created: dropping the gate would delete the live Ingress.
	_, gateObserved := observed[keyIngressGate]
	if fullname != "" && ((deletionOrdering && truthy(p.nested("ingress", "enabled"))) || gateObserved) {
		out[keyIngressGate] = object(true, nil, map[string]any{
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata":   map[string]any{"name": fullname, "namespace": releaseNamespace},
		})
		// Teardown only: the gate never holds up the App's readiness.
		ready[keyIngressGate] = true
	}

	// The Release outlives the gate.
	_, releaseObserved := observed[keyHelmRelease]
	if gateObserved && releaseObserved {
		out[keyUsageIngressGate] = map[string]any{
			"apiVersion": "protection.crossplane.io/v1beta1",
			"kind":       "Usage",
			"spec": map[string]any{
				"replayDeletion": true,
				"reason":         "The Release must outlive its Ingress until the load balancer is deleted",
				"of": map[string]any{
					"apiVersion": "helm.m.crossplane.io/v1beta1",
					"kind":       "Release",
					"resourceRef": map[string]any{
						"name": observed[keyHelmRelease].Resource.GetName(),
					},
				},
				"by": map[string]any{
					"apiVersion": "kubernetes.m.crossplane.io/v1alpha1",
					"kind":       "Object",
					"resourceRef": map[string]any{
						"name": observed[keyIngressGate].Resource.GetName(),
					},
				},
			},
		}
	}

	// The PV the PVC is bound to, kept once known, and followed to a new PV.
	var volumeName string
	if claim := observed[keyVolumeClaim].Resource; claim != nil {
		volumeName, _ = claim.GetString("status.atProvider.manifest.spec.volumeName")
	}
	pvName := volumeName
	if pvName == "" {
		if gate := observed[keyVolumeGate].Resource; gate != nil {
			pvName, _ = gate.GetString("spec.forProvider.manifest.metadata.name")
		}
	}
	if fullname != "" && deletionOrdering {
		out[keyVolumeClaim] = object(false, ptr.To(true), map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolumeClaim",
			"metadata":   map[string]any{"name": fullname, "namespace": releaseNamespace},
		})
		// The App is ready once the gate can be composed (the PVC is bound).
		ready[keyVolumeClaim] = volumeName != ""
	}
	_, volumeGateObserved := observed[keyVolumeGate]
	if pvName != "" && (deletionOrdering || volumeGateObserved) {
		out[keyVolumeGate] = object(true, nil, map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolume",
			"metadata":   map[string]any{"name": pvName},
		})
		ready[keyVolumeGate] = true
	}
	return out, ready
}

// fullname is the name of the chart's resources, as in `helm create` and
// Bitnami's common.names.fullname, from the release's name. It is empty until
// the Release has been observed.
func (p *parameters) fullname(release *composed.Unstructured) string {
	if release == nil {
		return ""
	}
	releaseName := release.GetAnnotations()["crossplane.io/external-name"]
	if releaseName == "" {
		return ""
	}
	chartName, _ := p.values["nameOverride"].(string)
	if chartName == "" && p.chartName != nil {
		chartName = *p.chartName
	}
	name, _ := p.values["fullnameOverride"].(string)
	if name == "" {
		name = releaseName
		if !strings.Contains(releaseName, chartName) {
			name = releaseName + "-" + chartName
		}
	}
	if len(name) > 63 {
		name = name[:63]
	}
	return strings.TrimSuffix(name, "-")
}

// nested is a value of the XR's helm.values, nil where any level is missing.
func (p *parameters) nested(path ...string) any {
	var cur any = p.values
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	return cur
}

// truthy is whether a chart value counts as set.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case map[string]any:
		return len(t) > 0
	case []any:
		return len(t) > 0
	}
	return true
}

func slicesContainsAny(s []string, want ...string) bool {
	for _, v := range s {
		for _, a := range want {
			if v == a {
				return true
			}
		}
	}
	return false
}
