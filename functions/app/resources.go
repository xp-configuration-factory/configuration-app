package main

import (
	"k8s.io/utils/ptr"

	helmv1beta1 "dev.upbound.io/models/io/crossplane/m/helm/v1beta1"
	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
)

// fixedValues are the chart values the composition always sets. Each key
// replaces the same top-level key of the XR's helm.values as a whole, except
// service, which is a default: see serviceValues.
func fixedValues() map[string]any {
	return map[string]any{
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
	}
}

// serviceValues is the XR's service values with the type defaulted to
// LoadBalancer: the App's own service values win.
func (p *parameters) serviceValues() map[string]any {
	service := map[string]any{}
	if given, ok := p.values["service"].(map[string]any); ok {
		for k, val := range given {
			service[k] = val
		}
	}
	if !truthy(service["type"]) {
		service["type"] = "LoadBalancer"
	}
	return service
}

// chartValues is the XR's helm.values with the fixed values over it.
func (p *parameters) chartValues() helmv1beta1.ReleaseSpecForProviderValues {
	v := helmv1beta1.ReleaseSpecForProviderValues{}
	for k, val := range p.values {
		v[k] = val
	}
	for k, val := range fixedValues() {
		v[k] = val
	}
	v["service"] = p.serviceValues()
	return v
}

// secretSet sets a chart value from a key of the credentials secret.
func (p *parameters) secretSet(name, key string) helmv1beta1.ReleaseSpecForProviderSetItem {
	return helmv1beta1.ReleaseSpecForProviderSetItem{
		Name: ptr.To(name),
		ValueFrom: &helmv1beta1.ReleaseSpecForProviderSetItemValueFrom{
			SecretKeyRef: &helmv1beta1.ReleaseSpecForProviderSetItemValueFromSecretKeyRef{
				Key:  ptr.To(key),
				Name: p.secretName,
			},
		},
	}
}

// helmRelease is the Helm release of the application. Crossplane adds the
// composition-resource-name annotation from the desired resources' keys.
func helmRelease(p *parameters) *helmv1beta1.Release {
	policies := make([]helmv1beta1.ReleaseSpecManagementPoliciesItem, len(p.managementPolicies))
	for i, m := range p.managementPolicies {
		policies[i] = helmv1beta1.ReleaseSpecManagementPoliciesItem(m)
	}
	values := p.chartValues()
	return &helmv1beta1.Release{
		APIVersion: ptr.To(helmv1beta1.ReleaseAPIVersionhelmMCrossplaneIoV1Beta1),
		Kind:       ptr.To(helmv1beta1.ReleaseKindRelease),
		Metadata:   &metav1.ObjectMeta{Labels: &p.labels},
		Spec: &helmv1beta1.ReleaseSpec{
			ForProvider: &helmv1beta1.ReleaseSpecForProvider{
				Chart: &helmv1beta1.ReleaseSpecForProviderChart{
					Name:       p.chartName,
					Repository: p.chartRepo,
					Version:    ptr.To(p.chartVersion),
				},
				Namespace: ptr.To(releaseNamespace),
				Set: &[]helmv1beta1.ReleaseSpecForProviderSetItem{
					p.secretSet("externalDatabase.host", "host"),
					p.secretSet("externalDatabase.user", "username"),
					p.secretSet("externalDatabase.password", "password"),
				},
				Values: &values,
				Wait:   p.wait,
			},
			ManagementPolicies: &policies,
			ProviderConfigRef: &helmv1beta1.ReleaseSpecProviderConfigRef{
				Kind: ptr.To("ProviderConfig"),
				Name: p.providerConfigName,
			},
			RollbackLimit: ptr.To(int32(3)),
		},
	}
}
