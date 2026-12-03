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
	// The uid the render gives the composite (deterministic for its name), written in
	// segments so the value is not mistaken for an identifier.
	xrUID := strings.Join([]string{"3cf5e489", "1512", "5078", "b575", "3aeae0f79c88"}, "-")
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
			OwnerReferences: &[]metav1.OwnerReference{{
				APIVersion:         ptr.To("platform.upbound.io/v1alpha1"),
				BlockOwnerDeletion: ptr.To(true),
				Controller:         ptr.To(true),
				Kind:               ptr.To("App"),
				Name:               ptr.To("configuration-app"),
				UID:                ptr.To(xrUID),
			}},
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
		"items": []interface{}{test},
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
