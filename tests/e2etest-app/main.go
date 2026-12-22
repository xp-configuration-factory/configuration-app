// Package main generates an E2ETest
package main

import (
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	platformv1alpha1 "dev.upbound.io/models/io/upbound/platform/v1alpha1"
	"encoding/json"
	"fmt"
	"k8s.io/utils/ptr"
	"os"
	"sigs.k8s.io/yaml"
)

func main() {
	app := platformv1alpha1.App{
		APIVersion: ptr.To(platformv1alpha1.AppAPIVersion("platform.upbound.io/v1alpha1")),
		Kind:       ptr.To(platformv1alpha1.AppKind("App")),
		Metadata: &metav1.ObjectMeta{
			Name:      ptr.To("configuration-app"),
			Namespace: ptr.To("default"),
			// Composes the teardown gates.
			Labels: &map[string]string{"platform.upbound.io/deletion-ordering": "enabled"},
		},
		Spec: &platformv1alpha1.AppSpec{
			Parameters: &platformv1alpha1.AppSpecParameters{
				Helm: &platformv1alpha1.AppSpecParametersHelm{
					Chart: &platformv1alpha1.AppSpecParametersHelmChart{
						Name:    ptr.To("ghost"),
						Repo:    ptr.To("oci://registry-1.docker.io/bitnamicharts"),
						Version: ptr.To("25.0.4"),
					},
					// No cloud load balancer: the in-tree controller's Classic
					// ELB leaves its security group behind when the ELB takes
					// more than a few seconds to release it. The Ingress has no
					// controller here; it only exercises the gate.
					Values: &map[string]any{
						"service": map[string]any{"type": "ClusterIP"},
						"ingress": map[string]any{"enabled": true},
					},
					Wait: ptr.To(false),
				},
				PasswordSecretRef: &platformv1alpha1.AppSpecParametersPasswordSecretRef{
					Namespace: ptr.To("default"),
					Name:      ptr.To("configuration-aws-database-mariadb-sql"),
				},
				ProviderConfigName: ptr.To("configuration-app"),
			},
		},
	}

	xr := func(apiVersion, kind, name string, parameters map[string]any) map[string]any {
		return map[string]any{
			"apiVersion": apiVersion,
			"kind":       kind,
			"metadata":   map[string]any{"name": name, "namespace": "default"},
			"spec":       map[string]any{"parameters": parameters},
		}
	}
	manifests := resourcesToItems[metav1alpha1.E2ETestSpecManifestsItem](
		app,
		xr("aws.platform.upbound.io/v1alpha1", "SQLInstance", "configuration-aws-database-mariadb", map[string]any{
			"region":               "us-west-2",
			"engine":               "mariadb",
			"engineVersion":        "11.8.3",
			"storageGB":            5,
			"autoGeneratePassword": true,
			"passwordSecretRef": map[string]any{
				"name": "mariadbsecret",
				"key":  "password",
			},
			"networkRef": map[string]any{"id": "configuration-app"},
		}),
		xr("aws.platform.upbound.io/v1alpha1", "EKS", "configuration-aws-eks", map[string]any{
			"id":      "configuration-app",
			"region":  "us-west-2",
			"version": "1.34",
			"nodes": map[string]any{
				"count":        1,
				"instanceType": "t3.small",
			},
		}),
	)

	configuration := func(name, pkg string) map[string]any {
		return map[string]any{
			"apiVersion": "pkg.crossplane.io/v1",
			"kind":       "Configuration",
			"metadata":   map[string]any{"name": name},
			"spec":       map[string]any{"package": pkg},
		}
	}
	database := configuration("configuration-aws-database", "xpkg.upbound.io/upbound/configuration-aws-database:v2.1.0")
	// v2.0.0 pins configuration-aws-network v2.0.0 and configuration-aws-eks
	// v2.3.0 pins v2.2.0, which can't both resolve: install its other
	// dependencies below until a release with network v2.2.0.
	database["spec"].(map[string]any)["skipDependencyResolution"] = true
	initResources := resourcesToItems[metav1alpha1.E2ETestSpecInitResourcesItem](
		configuration("configuration-aws-eks", "xpkg.upbound.io/upbound/configuration-aws-eks:v2.4.0"),
		configuration("configuration-aws-network", "xpkg.upbound.io/upbound/configuration-aws-network:v2.2.0"),
		database,
		map[string]any{
			"apiVersion": "pkg.crossplane.io/v1",
			"kind":       "Provider",
			"metadata":   map[string]any{"name": "upbound-provider-aws-rds"},
			"spec":       map[string]any{"package": "xpkg.upbound.io/upbound/provider-aws-rds:v2.10.0"},
		},
		map[string]any{
			"apiVersion": "pkg.crossplane.io/v1",
			"kind":       "Function",
			"metadata":   map[string]any{"name": "upbound-configuration-aws-databasesqlinstance"},
			"spec":       map[string]any{"package": "xpkg.upbound.io/upbound/configuration-aws-database_sqlinstance:v2.1.0"},
		},
		map[string]any{
			"apiVersion": "pkg.crossplane.io/v1",
			"kind":       "Provider",
			"metadata":   map[string]any{"name": "upbound-provider-family-aws"},
			"spec":       map[string]any{"package": "xpkg.upbound.io/upbound/provider-family-aws:v2.10.0"},
		},
	)

	extraResources := resourcesToItems[metav1alpha1.E2ETestSpecExtraResourcesItem](
		map[string]any{
			"apiVersion": "aws.m.upbound.io/v1beta1",
			"kind":       "ProviderConfig",
			"metadata":   map[string]any{"name": "default", "namespace": "default"},
			"spec": map[string]any{
				"credentials": map[string]any{
					"source": "Upbound",
					"upbound": map[string]any{
						"webIdentity": map[string]any{
							"roleARN": "arn:aws:iam::609897127049:role/solutions-e2e-provider-aws",
						},
					},
				},
			},
		},
		// Not a manifest: up deletes manifests all at once, and the nodes
		// (public subnets) lose the EC2 API with the network's routes
		// before the EBS CSI driver detaches and deletes the volume.
		// The workflow deletes extraResources after everything else.
		xr("aws.platform.upbound.io/v1alpha1", "Network", "configuration-app-network", map[string]any{
			"id":     "configuration-app",
			"region": "us-west-2",
		}),
	)

	test := metav1alpha1.E2ETest{
		APIVersion: ptr.To(metav1alpha1.E2ETestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.E2ETestKindE2ETest),
		Metadata: &metav1.ObjectMeta{
			Name: ptr.To("app"),
		},
		Spec: &metav1alpha1.E2ETestSpec{
			Crossplane: &metav1alpha1.E2ETestSpecCrossplane{
				State:   ptr.To(metav1alpha1.E2ETestSpecCrossplaneStateRunning),
				Version: ptr.To("2.5.0-up.1"),
				AutoUpgrade: &metav1alpha1.E2ETestSpecCrossplaneAutoUpgrade{
					Channel: ptr.To(metav1alpha1.E2ETestSpecCrossplaneAutoUpgradeChannelNone),
				},
			},
			CleanupTimeoutSeconds: ptr.To(600),
			DefaultConditions:     &[]string{"Ready"},
			Manifests:             &manifests,
			InitResources:         &initResources,
			ExtraResources:        &extraResources,
			SetupTimeoutSeconds:   ptr.To(600),
			SkipDelete:            ptr.To(false),
			TimeoutSeconds:        ptr.To(4500),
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
