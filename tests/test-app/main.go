// Package main generates a CompositionTest
package main

import (
	helmv1beta1 "dev.upbound.io/models/io/crossplane/m/helm/v1beta1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	platformv1alpha1 "dev.upbound.io/models/io/upbound/platform/v1alpha1"
	"encoding/json"
	"fmt"
	"k8s.io/utils/ptr"
	"os"
	"sigs.k8s.io/yaml"
	"strings"
)

func main() {
	labels := &map[string]string{
		"platform.upbound.io/deletion-ordering": "enabled",
		"test-label":                            "test-value",
	}
	secretKey := func(name, key string) helmv1beta1.ReleaseSpecForProviderSetItem {
		return helmv1beta1.ReleaseSpecForProviderSetItem{
			Name: ptr.To(name),
			ValueFrom: &helmv1beta1.ReleaseSpecForProviderSetItemValueFrom{
				SecretKeyRef: &helmv1beta1.ReleaseSpecForProviderSetItemValueFromSecretKeyRef{
					Key:  ptr.To(key),
					Name: ptr.To("configuration-app-mariadb"),
				},
			},
		}
	}

	app := platformv1alpha1.App{
		APIVersion: ptr.To(platformv1alpha1.AppAPIVersion("platform.upbound.io/v1alpha1")),
		Kind:       ptr.To(platformv1alpha1.AppKind("App")),
		Metadata: &metav1.ObjectMeta{
			Name:      ptr.To("configuration-app"),
			Namespace: ptr.To("default"),
			Labels:    labels,
		},
		Spec: &platformv1alpha1.AppSpec{
			Parameters: &platformv1alpha1.AppSpecParameters{
				Helm: &platformv1alpha1.AppSpecParametersHelm{
					Wait: ptr.To(false),
				},
				PasswordSecretRef: &platformv1alpha1.AppSpecParametersPasswordSecretRef{
					Name:      ptr.To("configuration-app-mariadb"),
					Namespace: ptr.To("default"),
				},
				ProviderConfigName: ptr.To("uptest"),
			},
		},
		// The composition reports the chart it deploys; the release name and
		// state appear once the Release is observed.
		Status: &platformv1alpha1.AppStatus{
			Chart:            ptr.To("ghost"),
			ChartVersion:     ptr.To("25.0.4"),
			ReleaseNamespace: ptr.To("ghost"),
		},
	}

	release := helmv1beta1.Release{
		APIVersion: ptr.To(helmv1beta1.ReleaseAPIVersionhelmMCrossplaneIoV1Beta1),
		Kind:       ptr.To(helmv1beta1.ReleaseKindRelease),
		Metadata: &metav1.ObjectMeta{
			Annotations: &map[string]string{"crossplane.io/composition-resource-name": "helmRelease"},
			Labels:      labels,
		},
		Spec: &helmv1beta1.ReleaseSpec{
			ManagementPolicies: &[]helmv1beta1.ReleaseSpecManagementPoliciesItem{
				helmv1beta1.ReleaseSpecManagementPoliciesItemReleaseSpecManagementPoliciesItem,
			},
			ForProvider: &helmv1beta1.ReleaseSpecForProvider{
				Chart: &helmv1beta1.ReleaseSpecForProviderChart{
					Name:       ptr.To("ghost"),
					Repository: ptr.To("oci://registry-1.docker.io/bitnamicharts"),
					Version:    ptr.To("25.0.4"),
				},
				Namespace: ptr.To("ghost"),
				Set: &[]helmv1beta1.ReleaseSpecForProviderSetItem{
					secretKey("externalDatabase.host", "host"),
					secretKey("externalDatabase.user", "username"),
					secretKey("externalDatabase.password", "password"),
				},
				Values: &helmv1beta1.ReleaseSpecForProviderValues{
					"image": map[string]any{
						"registry":   "docker.io",
						"repository": "bitnamilegacy/ghost",
						"tag":        "6.0.5-debian-12-r0",
						"debug":      true,
					},
					"volumePermissions": map[string]any{
						"enabled": true,
						"image": map[string]any{
							"registry":   "docker.io",
							"repository": "bitnamilegacy/os-shell",
							"tag":        "12-debian-12-r51",
						},
					},
					"service":     map[string]any{"type": "LoadBalancer"},
					"persistence": map[string]any{"size": "10Gi"},
					"mysql":       map[string]any{"enabled": false},
					"externalDatabase": map[string]any{
						"port":     3306,
						"database": "upbound",
						"ssl":      true,
					},
					"extraEnvVars": []any{
						map[string]any{
							"name":  "database__connection__ssl__rejectUnauthorized",
							"value": "false",
						},
					},
					"ghostBlogTitle": "Upbound Rocks!",
					"ghostHost":      "upboundrocks.cloud",
				},
				Wait: ptr.To(false),
			},
			ProviderConfigRef: &helmv1beta1.ReleaseSpecProviderConfigRef{
				Kind: ptr.To("ProviderConfig"),
				Name: ptr.To("uptest"),
			},
			RollbackLimit: ptr.To(int32(3)),
		},
	}

	assertResources := resourcesToItems[metav1alpha1.CompositionTestSpecAssertResourcesItem](app, release)
	test := metav1alpha1.CompositionTest{
		APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("app"),
		},
		Spec: &metav1alpha1.CompositionTestSpec{
			AssertResources: &assertResources,
			CompositionPath: ptr.To("apis/apps/composition.yaml"),
			XrPath:          ptr.To("examples/app/app-xr.yaml"),
			XrdPath:         ptr.To("apis/apps/definition.yaml"),
			TimeoutSeconds:  ptr.To(60),
			Validate:        ptr.To(false),
		},
	}

	// Wrap in items array as expected by the test runner
	output := map[string]interface{}{
		"items": append([]interface{}{test}, gateTests()...),
	}
	out, err := yaml.Marshal(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

func toItem[T any](resource interface{}) T {
	var item T
	if err := convertViaJSON(&item, resource); err != nil {
		panic(fmt.Sprintf("converting item: %v", err))
	}
	return item
}
func resourcesToItems[T any](resources ...interface{}) []T {
	items := make([]T, 0, len(resources))
	for _, res := range resources {
		items = append(items, toItem[T](res))
	}
	return items
}
func convertViaJSON(to, from any) error {
	bs, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(bs, to)
}

// gateTests are the CompositionTests of the teardown gates.
func gateTests() []interface{} {
	// The XRs are inline: the gates depend on observed resources and on the
	// labels and values of the XR, not on the example.
	xr := func(name string, labels map[string]string, policies []string, values map[string]any) map[string]any {
		return map[string]any{
			"apiVersion": "platform.upbound.io/v1alpha1",
			"kind":       "App",
			"metadata":   map[string]any{"name": name, "namespace": "default", "labels": labels},
			"spec": map[string]any{"parameters": map[string]any{
				"managementPolicies": policies,
				"helm": map[string]any{
					"chart":  map[string]any{"name": "ghost", "repo": "oci://registry-1.docker.io/bitnamicharts"},
					"values": values,
					"wait":   false,
				},
				"passwordSecretRef":  map[string]any{"name": name + "-mariadb", "namespace": "default"},
				"providerConfigName": "uptest",
			}},
		}
	}
	// The Release as observed: its external name is what the gates name the
	// chart's resources after.
	observedRelease := func(name string) map[string]any {
		return map[string]any{
			"apiVersion": "helm.m.crossplane.io/v1beta1",
			"kind":       "Release",
			"metadata": map[string]any{
				"name":      name,
				"namespace": "default",
				"annotations": map[string]any{
					"crossplane.io/composition-resource-name": "helmRelease",
					"crossplane.io/external-name":             name,
				},
			},
			"spec": map[string]any{"forProvider": map[string]any{"chart": map[string]any{"name": "ghost"}}},
		}
	}
	// A gate as composed: an Object with the given policies on the manifest.
	gate := func(resourceName string, policies []string, manifest map[string]any) map[string]any {
		return map[string]any{
			"apiVersion": "kubernetes.m.crossplane.io/v1alpha1",
			"kind":       "Object",
			"metadata": map[string]any{
				"annotations": map[string]any{"crossplane.io/composition-resource-name": resourceName},
			},
			"spec": map[string]any{
				"managementPolicies": policies,
				"providerConfigRef":  map[string]any{"kind": "ProviderConfig", "name": "uptest"},
				"forProvider":        map[string]any{"manifest": manifest},
			},
		}
	}
	ingress := func(name string) map[string]any {
		return map[string]any{
			"apiVersion": "networking.k8s.io/v1",
			"kind":       "Ingress",
			"metadata":   map[string]any{"name": name, "namespace": "ghost"},
		}
	}
	// An Object as observed, with the manifest it reports.
	observedObject := func(resourceName string, manifest map[string]any) map[string]any {
		return map[string]any{
			"apiVersion": "kubernetes.m.crossplane.io/v1alpha1",
			"kind":       "Object",
			"metadata": map[string]any{
				"name":        "configuration-app-" + strings.ToLower(resourceName),
				"namespace":   "default",
				"annotations": map[string]any{"crossplane.io/composition-resource-name": resourceName},
			},
			"spec":   map[string]any{"forProvider": map[string]any{"manifest": manifest}},
			"status": map[string]any{"atProvider": map[string]any{"manifest": manifest}},
		}
	}
	pv := func(name string) map[string]any {
		return map[string]any{"apiVersion": "v1", "kind": "PersistentVolume", "metadata": map[string]any{"name": name}}
	}
	pvc := func(name string, spec map[string]any) map[string]any {
		m := map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolumeClaim",
			"metadata":   map[string]any{"name": name, "namespace": "ghost"},
		}
		if spec != nil {
			m["spec"] = spec
		}
		return m
	}

	enabled := map[string]string{"platform.upbound.io/deletion-ordering": "enabled"}
	all := []string{"*"}
	noDelete := []string{"Create", "Observe", "Update", "LateInitialize"}

	spec := func(xr map[string]any, observed, assert []map[string]any) *metav1alpha1.CompositionTestSpec {
		return &metav1alpha1.CompositionTestSpec{
			Xr:                &xr,
			ObservedResources: toItems[metav1alpha1.CompositionTestSpecObservedResourcesItem](observed),
			AssertResources:   toItems[metav1alpha1.CompositionTestSpecAssertResourcesItem](assert),
			CompositionPath:   ptr.To("apis/apps/composition.yaml"),
			XrdPath:           ptr.To("apis/apps/definition.yaml"),
			TimeoutSeconds:    ptr.To(60),
			Validate:          ptr.To(false),
		}
	}
	test := func(name string, spec *metav1alpha1.CompositionTestSpec) metav1alpha1.CompositionTest {
		return metav1alpha1.CompositionTest{
			APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
			Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
			Metadata:   &metav1.ObjectMeta{Name: ptr.To(name)},
			Spec:       spec,
		}
	}

	return []interface{}{
		// Once the Release is observed, an observe-only Object on the chart's
		// Ingress (fullname, e.g. <release>-<chart>) waits for its load balancer.
		test("app-teardown-gate", spec(
			xr("configuration-app", enabled, all, map[string]any{"ingress": map[string]any{"enabled": true}}),
			[]map[string]any{observedRelease("configuration-app-6bcc0e315135")},
			[]map[string]any{gate("ingressGate", []string{"Observe", "Delete"}, ingress("configuration-app-6bcc0e315135-ghost"))},
		)),
		// A release name that contains the chart name (fullname = release name),
		// the gate observed: the Release outlives it. The gate stays without the
		// label (dropping it would delete the Ingress), and is observe-only for an
		// XR that may not delete. The App's service values win over the
		// LoadBalancer default.
		test("app-teardown-gate-kept", spec(
			xr("blog-ghost", map[string]string{}, noDelete, map[string]any{
				"ingress": map[string]any{"enabled": true},
				"service": map[string]any{"type": "ClusterIP", "annotations": map[string]any{"example.com/a": "b"}},
			}),
			[]map[string]any{
				observedRelease("blog-ghost-3e6b06a0b502"),
				{
					"apiVersion": "kubernetes.m.crossplane.io/v1alpha1",
					"kind":       "Object",
					"metadata": map[string]any{
						"name":        "blog-ghost-6f5e4d3c2b1a",
						"namespace":   "default",
						"annotations": map[string]any{"crossplane.io/composition-resource-name": "ingressGate"},
					},
					"spec": map[string]any{"forProvider": map[string]any{"manifest": map[string]any{}}},
				},
			},
			[]map[string]any{
				gate("ingressGate", []string{"Observe"}, ingress("blog-ghost-3e6b06a0b502")),
				{
					"apiVersion": "protection.crossplane.io/v1beta1",
					"kind":       "Usage",
					"metadata": map[string]any{
						"annotations": map[string]any{"crossplane.io/composition-resource-name": "usageReleaseByIngressGate"},
					},
					"spec": map[string]any{
						"replayDeletion": true,
						"reason":         "The Release must outlive its Ingress until the load balancer is deleted",
						"of": map[string]any{
							"apiVersion":  "helm.m.crossplane.io/v1beta1",
							"kind":        "Release",
							"resourceRef": map[string]any{"name": "blog-ghost-3e6b06a0b502"},
						},
						"by": map[string]any{
							"apiVersion":  "kubernetes.m.crossplane.io/v1alpha1",
							"kind":        "Object",
							"resourceRef": map[string]any{"name": "blog-ghost-6f5e4d3c2b1a"},
						},
					},
				},
				{
					"apiVersion": "helm.m.crossplane.io/v1beta1",
					"kind":       "Release",
					"metadata": map[string]any{
						"annotations": map[string]any{"crossplane.io/composition-resource-name": "helmRelease"},
					},
					"spec": map[string]any{"forProvider": map[string]any{"values": map[string]any{
						"service": map[string]any{"type": "ClusterIP", "annotations": map[string]any{"example.com/a": "b"}},
					}}},
				},
			},
		)),
		// Volume gate: an observe-only Object reads the PVC's volume; the gate on
		// that PV makes deleting the App wait until the CSI driver has deleted
		// the volume.
		test("app-volume-gate", spec(
			xr("configuration-app", enabled, all, map[string]any{}),
			[]map[string]any{
				observedRelease("configuration-app-6bcc0e315135"),
				observedObject("volumeClaim", pvc("configuration-app-6bcc0e315135-ghost", map[string]any{"volumeName": "pvc-0a1b2c3d"})),
			},
			[]map[string]any{
				gate("volumeClaim", []string{"Observe"}, pvc("configuration-app-6bcc0e315135-ghost", nil)),
				gate("volumeGate", []string{"Observe", "Delete"}, pv("pvc-0a1b2c3d")),
			},
		)),
		// The gate stays without the label (dropping it would delete the PV) and
		// is observe-only for an XR that may not delete.
		test("app-volume-gate-kept", spec(
			xr("configuration-app", map[string]string{}, noDelete, map[string]any{}),
			[]map[string]any{
				observedRelease("configuration-app-6bcc0e315135"),
				observedObject("volumeGate", pv("pvc-0a1b2c3d")),
			},
			[]map[string]any{
				gate("volumeGate", []string{"Observe"}, pv("pvc-0a1b2c3d")),
			},
		)),
	}
}

func toItems[T any](resources []map[string]any) *[]T {
	items := make([]T, 0, len(resources))
	for _, res := range resources {
		items = append(items, toItem[T](res))
	}
	return &items
}
