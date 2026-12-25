package main

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"

	appv1alpha1 "dev.upbound.io/models/io/upbound/platform/v1alpha1"
)

// Function composes the Helm release of an App.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction composes the Helm Release of an App XR.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	f.log.Info("Running function", "tag", req.GetMeta().GetTag())
	rsp := response.To(req, response.DefaultTTL)

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get observed composite resource"))
		return rsp, nil
	}
	var xr appv1alpha1.App
	if err := convertViaJSON(&xr, oxr.Resource); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot convert composite resource"))
		return rsp, nil
	}

	p, err := parseParameters(&xr)
	if err != nil {
		response.Fatal(rsp, err)
		return rsp, nil
	}

	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get desired composed resources"))
		return rsp, nil
	}

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get observed composed resources"))
		return rsp, nil
	}

	resources := map[resource.Name]any{keyHelmRelease: helmRelease(p)}
	gated, ready := gates(p, observed)
	maps.Copy(resources, gated)
	for name, r := range resources {
		c := composed.New()
		if err := convertViaJSON(c, r); err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot convert %s", name))
			return rsp, nil
		}
		d := &resource.DesiredComposed{Resource: c}
		if isReady, ok := ready[name]; ok {
			d.Ready = resource.ReadyFalse
			if isReady {
				d.Ready = resource.ReadyTrue
			}
		}
		desired[name] = d
	}

	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set desired composed resources"))
		return rsp, nil
	}

	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get desired composite resource"))
		return rsp, nil
	}
	for path, value := range status(p, observed[keyHelmRelease].Resource) {
		if err := dxr.Resource.SetValue(path, value); err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot set %s", path))
			return rsp, nil
		}
	}
	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set desired composite resource"))
		return rsp, nil
	}
	return rsp, nil
}

// status is what the XR reports, by field path. The chart and the namespace
// come from what the function composes; the release name and state come from
// the observed Release, and are left out until it has been observed.
func status(p *parameters, observed *composed.Unstructured) map[string]any {
	s := map[string]any{
		"status.releaseNamespace": releaseNamespace,
		"status.chartVersion":     p.chartVersion,
	}
	if p.chartName != nil {
		s["status.chart"] = *p.chartName
	}
	if observed == nil {
		return s
	}
	// provider-helm names the Helm release after the external name, which
	// defaults to the Release's own name.
	name := observed.GetAnnotations()["crossplane.io/external-name"]
	if name == "" {
		name = observed.GetName()
	}
	if name != "" {
		s["status.releaseName"] = name
	}
	if state, err := observed.GetString("status.atProvider.state"); err == nil && state != "" {
		s["status.releaseState"] = state
	}
	return s
}

// convertViaJSON converts between the generated models, which are not
// runtime.Objects, and the SDK's resource types.
func convertViaJSON(to, from any) error {
	bs, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(bs, to)
}
