package main

import (
	"context"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const (
	chart  = `"chart":{"name":"ghost","repo":"oci://registry.example/charts","version":"1.2.3"}`
	secret = `"passwordSecretRef":{"namespace":"default","name":"db"}`
)

func xrJSON(metadata, params string) string {
	return `{"apiVersion":"platform.upbound.io/v1alpha1","kind":"App","metadata":{"name":"a","namespace":"default"` + metadata + `},"spec":{"parameters":` + params + `}}`
}

func run(t *testing.T, xr string) *fnv1.RunFunctionResponse {
	t.Helper()
	req := &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
	}
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return rsp
}

func fatals(rsp *fnv1.RunFunctionResponse) []string {
	var msgs []string
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			msgs = append(msgs, r.GetMessage())
		}
	}
	return msgs
}

// release returns the composed Release, failing the test on any other
// resource set or a fatal result.
func release(t *testing.T, rsp *fnv1.RunFunctionResponse) map[string]any {
	t.Helper()
	if f := fatals(rsp); len(f) != 0 {
		t.Fatalf("fatal results: %q", f)
	}
	var names []string
	for n := range rsp.GetDesired().GetResources() {
		names = append(names, n)
	}
	if !slices.Equal(names, []string{keyHelmRelease}) {
		t.Fatalf("desired resources: want [%s], got %v", keyHelmRelease, names)
	}
	return rsp.GetDesired().GetResources()[keyHelmRelease].GetResource().AsMap()
}

func get(t *testing.T, m map[string]any, path ...string) any {
	t.Helper()
	var cur any = m
	for _, k := range path {
		next, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = next[k]
	}
	return cur
}

func TestRelease(t *testing.T) {
	rel := release(t, run(t, xrJSON(`,"labels":{"team":"a"}`,
		`{"managementPolicies":["Create","Observe"],"providerConfigName":"uptest","helm":{`+chart+`,"wait":false},`+secret+`}`)))

	want := map[string]any{
		"apiVersion": "helm.m.crossplane.io/v1beta1",
		"kind":       "Release",
		"metadata":   map[string]any{"labels": map[string]any{"team": "a"}},
		"spec": map[string]any{
			"managementPolicies": []any{"Create", "Observe"},
			"providerConfigRef":  map[string]any{"kind": "ProviderConfig", "name": "uptest"},
			"rollbackLimit":      float64(3),
			"forProvider": map[string]any{
				"chart":     map[string]any{"name": "ghost", "repository": "oci://registry.example/charts", "version": "1.2.3"},
				"namespace": "ghost",
				"wait":      false,
				"set": []any{
					secretSet("externalDatabase.host", "host"),
					secretSet("externalDatabase.user", "username"),
					secretSet("externalDatabase.password", "password"),
				},
				"values": map[string]any{
					"image": map[string]any{
						"registry": "docker.io", "repository": "bitnamilegacy/ghost", "tag": "6.0.5-debian-12-r0", "debug": true,
					},
					"volumePermissions": map[string]any{
						"enabled": true,
						"image": map[string]any{
							"registry": "docker.io", "repository": "bitnamilegacy/os-shell", "tag": "12-debian-12-r51",
						},
					},
					"service":     map[string]any{"type": "LoadBalancer"},
					"persistence": map[string]any{"size": "10Gi"},
					"mysql":       map[string]any{"enabled": false},
					"externalDatabase": map[string]any{
						"port": float64(3306), "database": "upbound", "ssl": true,
					},
					"extraEnvVars": []any{map[string]any{
						"name": "database__connection__ssl__rejectUnauthorized", "value": "false",
					}},
					"ghostBlogTitle": "Upbound Rocks!",
					"ghostHost":      "upboundrocks.cloud",
				},
			},
		},
	}
	if diff := cmp.Diff(want, rel); diff != "" {
		t.Errorf("release (-want, +got):\n%s", diff)
	}
}

func secretSet(name, key string) map[string]any {
	return map[string]any{
		"name":      name,
		"valueFrom": map[string]any{"secretKeyRef": map[string]any{"key": key, "name": "db"}},
	}
}

func TestDefaults(t *testing.T) {
	cases := map[string]struct {
		params       string
		wantPolicies []any
		wantVersion  string
		wantConfig   any
		wantWait     any
	}{
		"Minimal": {
			params:       `{"helm":{"chart":{"name":"ghost"}},` + secret + `}`,
			wantPolicies: []any{"*"},
			wantVersion:  "25.0.4",
		},
		"EmptyPoliciesAndVersion": {
			params:       `{"managementPolicies":[],"helm":{"chart":{"name":"ghost","version":""}},` + secret + `}`,
			wantPolicies: []any{"*"},
			wantVersion:  "25.0.4",
		},
		"ProviderConfigAndWait": {
			params:       `{"providerConfigName":"other","helm":{"chart":{"name":"ghost"},"wait":true},` + secret + `}`,
			wantPolicies: []any{"*"},
			wantVersion:  "25.0.4",
			wantConfig:   "other",
			wantWait:     true,
		},
		"EmptyProviderConfig": {
			params:       `{"providerConfigName":"","helm":{"chart":{"name":"ghost"}},` + secret + `}`,
			wantPolicies: []any{"*"},
			wantVersion:  "25.0.4",
			wantConfig:   "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rel := release(t, run(t, xrJSON("", tc.params)))
			if diff := cmp.Diff(tc.wantPolicies, get(t, rel, "spec", "managementPolicies")); diff != "" {
				t.Errorf("managementPolicies (-want, +got):\n%s", diff)
			}
			if got := get(t, rel, "spec", "forProvider", "chart", "version"); got != tc.wantVersion {
				t.Errorf("chart version: want %q, got %v", tc.wantVersion, got)
			}
			if got := get(t, rel, "spec", "providerConfigRef", "name"); got != tc.wantConfig {
				t.Errorf("providerConfigRef.name: want %v, got %v", tc.wantConfig, got)
			}
			if got := get(t, rel, "spec", "providerConfigRef", "kind"); got != "ProviderConfig" {
				t.Errorf("providerConfigRef.kind: got %v", got)
			}
			if got := get(t, rel, "spec", "forProvider", "wait"); got != tc.wantWait {
				t.Errorf("wait: want %v, got %v", tc.wantWait, got)
			}
			// Without XR labels the release still carries an empty label map.
			if diff := cmp.Diff(map[string]any{}, get(t, rel, "metadata", "labels")); diff != "" {
				t.Errorf("labels (-want, +got):\n%s", diff)
			}
		})
	}
}

// The fixed values replace the XR's value of the same top-level key as a
// whole; every other XR value passes through.
func TestValuesMerge(t *testing.T) {
	rel := release(t, run(t, xrJSON("", `{"helm":{`+chart+`,"values":{
		"service":{"type":"ClusterIP","port":80},
		"persistence":{"size":"1Gi"},
		"custom":{"list":[1,"a"]}}},`+secret+`}`)))

	values, _ := get(t, rel, "spec", "forProvider", "values").(map[string]any)
	if diff := cmp.Diff(map[string]any{"type": "LoadBalancer"}, values["service"]); diff != "" {
		t.Errorf("service (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"size": "10Gi"}, values["persistence"]); diff != "" {
		t.Errorf("persistence (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"list": []any{float64(1), "a"}}, values["custom"]); diff != "" {
		t.Errorf("custom (-want, +got):\n%s", diff)
	}
}

func TestFatal(t *testing.T) {
	cases := map[string]struct {
		xr   string
		want string
	}{
		"NoParameters": {
			xr:   `{"apiVersion":"platform.upbound.io/v1alpha1","kind":"App","metadata":{"name":"a","namespace":"default"},"spec":{}}`,
			want: "spec.parameters is required",
		},
		"NoHelm": {
			xr:   xrJSON("", `{`+secret+`}`),
			want: "spec.parameters.helm is required",
		},
		"NoChart": {
			xr:   xrJSON("", `{"helm":{"wait":false},`+secret+`}`),
			want: "spec.parameters.helm.chart is required",
		},
		"NoSecretRef": {
			xr:   xrJSON("", `{"helm":{`+chart+`}}`),
			want: "spec.parameters.passwordSecretRef is required",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rsp := run(t, tc.xr)
			if got := fatals(rsp); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("fatal results: want [%s], got %q", tc.want, got)
			}
			if n := len(rsp.GetDesired().GetResources()); n != 0 {
				t.Errorf("desired resources: want none, got %d", n)
			}
		})
	}
}

// The XR reports the chart it deploys; the release name and state are added
// from the observed Release.
func TestStatus(t *testing.T) {
	cases := map[string]struct {
		observed string
		want     map[string]any
	}{
		"NotObserved": {
			want: map[string]any{"chart": "ghost", "chartVersion": "1.2.3", "releaseNamespace": "ghost"},
		},
		"ObservedByName": {
			observed: `{"apiVersion":"helm.m.crossplane.io/v1beta1","kind":"Release","metadata":{"name":"a-x7k2"},"status":{"atProvider":{"state":"deployed"}}}`,
			want: map[string]any{
				"chart": "ghost", "chartVersion": "1.2.3", "releaseNamespace": "ghost",
				"releaseName": "a-x7k2", "releaseState": "deployed",
			},
		},
		"ObservedByExternalName": {
			observed: `{"apiVersion":"helm.m.crossplane.io/v1beta1","kind":"Release","metadata":{"name":"a-x7k2","annotations":{"crossplane.io/external-name":"blog"}}}`,
			want: map[string]any{
				"chart": "ghost", "chartVersion": "1.2.3", "releaseNamespace": "ghost",
				"releaseName": "blog",
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := &fnv1.RunFunctionRequest{
				Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xrJSON("", `{"helm":{`+chart+`},`+secret+`}`))}},
			}
			if tc.observed != "" {
				req.Observed.Resources = map[string]*fnv1.Resource{keyHelmRelease: {Resource: resource.MustStructJSON(tc.observed)}}
			}
			rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if f := fatals(rsp); len(f) != 0 {
				t.Fatalf("fatal results: %q", f)
			}
			got := rsp.GetDesired().GetComposite().GetResource().AsMap()["status"]
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("status (-want, +got):\n%s", diff)
			}
		})
	}
}
