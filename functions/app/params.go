package main

import (
	"github.com/crossplane/function-sdk-go/errors"

	appv1alpha1 "dev.upbound.io/models/io/upbound/platform/v1alpha1"
)

// The composition resource names this function emits.
const keyHelmRelease = "helmRelease"

// releaseNamespace is the namespace the Helm release is installed into.
const releaseNamespace = "ghost"

// defaultChartVersion is the chart version used when the XR names none.
const defaultChartVersion = "25.0.4"

// parameters are the XR's spec.parameters, validated and defaulted.
type parameters struct {
	labels             map[string]string
	managementPolicies []string
	providerConfigName *string

	chartName    *string
	chartRepo    *string
	chartVersion string
	values       map[string]any
	wait         *bool

	secretName *string
}

func parseParameters(xr *appv1alpha1.App) (*parameters, error) {
	// The release cannot be composed without these objects: the chart and the
	// credentials secret are what it installs and reads.
	if xr.Spec == nil || xr.Spec.Parameters == nil {
		return nil, errors.New("spec.parameters is required")
	}
	in := xr.Spec.Parameters
	if in.Helm == nil {
		return nil, errors.New("spec.parameters.helm is required")
	}
	if in.Helm.Chart == nil {
		return nil, errors.New("spec.parameters.helm.chart is required")
	}
	if in.PasswordSecretRef == nil {
		return nil, errors.New("spec.parameters.passwordSecretRef is required")
	}

	p := &parameters{
		labels:             map[string]string{},
		providerConfigName: in.ProviderConfigName,
		chartName:          in.Helm.Chart.Name,
		chartRepo:          in.Helm.Chart.Repo,
		chartVersion:       defaultChartVersion,
		values:             map[string]any{},
		wait:               in.Helm.Wait,
		secretName:         in.PasswordSecretRef.Name,
	}
	if xr.Metadata != nil && xr.Metadata.Labels != nil {
		for k, v := range *xr.Metadata.Labels {
			p.labels[k] = v
		}
	}
	if in.ManagementPolicies != nil {
		for _, m := range *in.ManagementPolicies {
			p.managementPolicies = append(p.managementPolicies, string(m))
		}
	}
	if len(p.managementPolicies) == 0 {
		p.managementPolicies = []string{"*"}
	}
	if in.Helm.Chart.Version != nil && *in.Helm.Chart.Version != "" {
		p.chartVersion = *in.Helm.Chart.Version
	}
	if in.Helm.Values != nil {
		for k, v := range *in.Helm.Values {
			p.values[k] = v
		}
	}
	return p, nil
}
