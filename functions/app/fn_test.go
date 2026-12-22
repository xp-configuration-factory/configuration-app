package main

import (
	"context"
	"slices"
	"strings"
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
// whole; every other XR value passes through. The service is a default: the
// XR's own service values win.
func TestValuesMerge(t *testing.T) {
	rel := release(t, run(t, xrJSON("", `{"helm":{`+chart+`,"values":{
		"service":{"type":"ClusterIP","port":80},
		"persistence":{"size":"1Gi"},
		"custom":{"list":[1,"a"]}}},`+secret+`}`)))

	values, _ := get(t, rel, "spec", "forProvider", "values").(map[string]any)
	if diff := cmp.Diff(map[string]any{"type": "ClusterIP", "port": float64(80)}, values["service"]); diff != "" {
		t.Errorf("service (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"size": "10Gi"}, values["persistence"]); diff != "" {
		t.Errorf("persistence (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"list": []any{float64(1), "a"}}, values["custom"]); diff != "" {
		t.Errorf("custom (-want, +got):\n%s", diff)
	}
}

// The service type defaults to LoadBalancer, whatever else the XR sets on the
// service.
func TestServiceType(t *testing.T) {
	cases := map[string]struct {
		values string
		want   map[string]any
	}{
		"NoValues":    {values: ``, want: map[string]any{"type": "LoadBalancer"}},
		"NoService":   {values: `,"values":{"custom":1}`, want: map[string]any{"type": "LoadBalancer"}},
		"EmptyType":   {values: `,"values":{"service":{"type":"","port":80}}`, want: map[string]any{"type": "LoadBalancer", "port": float64(80)}},
		"OtherFields": {values: `,"values":{"service":{"annotations":{"a":"b"}}}`, want: map[string]any{"type": "LoadBalancer", "annotations": map[string]any{"a": "b"}}},
		"NodePort":    {values: `,"values":{"service":{"type":"NodePort"}}`, want: map[string]any{"type": "NodePort"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rel := release(t, run(t, xrJSON("", `{"helm":{`+chart+tc.values+`},`+secret+`}`)))
			if diff := cmp.Diff(tc.want, get(t, rel, "spec", "forProvider", "values", "service")); diff != "" {
				t.Errorf("service (-want, +got):\n%s", diff)
			}
		})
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

const (
	gatedLabels = `,"labels":{"platform.upbound.io/deletion-ordering":"enabled"}`
	ingressOn   = `,"values":{"ingress":{"enabled":true}}`
)

// observedRelease is a Release as observed, whose name and external name are
// what the gates derive the chart's resource names from.
func observedRelease(external string) *fnv1.Resource {
	return &fnv1.Resource{Resource: resource.MustStructJSON(
		`{"apiVersion":"helm.m.crossplane.io/v1beta1","kind":"Release","metadata":{"name":"` + external + `","annotations":{"crossplane.io/external-name":"` + external + `"}}}`)}
}

func observedObject(name, spec, status string) *fnv1.Resource {
	return &fnv1.Resource{Resource: resource.MustStructJSON(
		`{"apiVersion":"kubernetes.m.crossplane.io/v1alpha1","kind":"Object","metadata":{"name":"` + name + `"},"spec":` + spec + `,"status":` + status + `}`)}
}

// runGates runs the function with the observed composed resources and returns
// the desired ones.
func runGates(t *testing.T, xr string, observed map[string]*fnv1.Resource) map[string]*fnv1.Resource {
	t.Helper()
	req := &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{
			Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)},
			Resources: observed,
		},
	}
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if f := fatals(rsp); len(f) != 0 {
		t.Fatalf("fatal results: %q", f)
	}
	return rsp.GetDesired().GetResources()
}

func names(m map[string]*fnv1.Resource) []string {
	var out []string
	for n := range m {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func manifestOf(t *testing.T, r *fnv1.Resource) map[string]any {
	t.Helper()
	m, _ := get(t, r.GetResource().AsMap(), "spec", "forProvider", "manifest").(map[string]any)
	return m
}

func policiesOf(t *testing.T, r *fnv1.Resource) any {
	t.Helper()
	return get(t, r.GetResource().AsMap(), "spec", "managementPolicies")
}

// Until the Release is observed there is nothing to name the chart's
// resources after, so no gate is composed.
func TestGatesWaitForRelease(t *testing.T) {
	got := runGates(t, xrJSON(gatedLabels, `{"helm":{`+chart+ingressOn+`},`+secret+`}`), nil)
	if diff := cmp.Diff([]string{keyHelmRelease}, names(got)); diff != "" {
		t.Errorf("desired resources (-want, +got):\n%s", diff)
	}
}

// With the label, the Ingress is gated: an observe-only Object on the chart's
// Ingress that deletes it with the App.
func TestIngressGate(t *testing.T) {
	got := runGates(t, xrJSON(gatedLabels, `{"providerConfigName":"uptest","helm":{`+chart+ingressOn+`},`+secret+`}`),
		map[string]*fnv1.Resource{keyHelmRelease: observedRelease("a-6bcc0e315135")})

	// The volume gate has no volume to follow yet.
	if diff := cmp.Diff([]string{keyHelmRelease, keyIngressGate, keyVolumeClaim}, names(got)); diff != "" {
		t.Fatalf("desired resources (-want, +got):\n%s", diff)
	}
	gate := got[keyIngressGate]
	if diff := cmp.Diff(map[string]any{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "Ingress",
		"metadata":   map[string]any{"name": "a-6bcc0e315135-ghost", "namespace": "ghost"},
	}, manifestOf(t, gate)); diff != "" {
		t.Errorf("manifest (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff([]any{"Observe", "Delete"}, policiesOf(t, gate)); diff != "" {
		t.Errorf("managementPolicies (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"kind": "ProviderConfig", "name": "uptest"}, get(t, gate.GetResource().AsMap(), "spec", "providerConfigRef")); diff != "" {
		t.Errorf("providerConfigRef (-want, +got):\n%s", diff)
	}
	if gate.GetReady() != fnv1.Ready_READY_TRUE {
		t.Errorf("ingress gate ready: want READY_TRUE, got %v", gate.GetReady())
	}
}

// Without the label or without an Ingress, nothing is gated.
func TestGatesOptIn(t *testing.T) {
	cases := map[string]struct {
		metadata, helm string
	}{
		"NoLabel":     {metadata: ``, helm: chart + ingressOn},
		"LabelNoIngr": {metadata: gatedLabels, helm: chart + `,"values":{"ingress":{"enabled":false}}`},
		"LabelOff":    {metadata: `,"labels":{"platform.upbound.io/deletion-ordering":"disabled"}`, helm: chart + ingressOn},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := runGates(t, xrJSON(tc.metadata, `{"helm":{`+tc.helm+`},`+secret+`}`),
				map[string]*fnv1.Resource{keyHelmRelease: observedRelease("a-6bcc0e315135")})
			want := []string{keyHelmRelease}
			if tc.metadata == gatedLabels {
				// The volume gate is opt-in by the label alone.
				want = append(want, keyVolumeClaim)
			}
			if diff := cmp.Diff(want, names(got)); diff != "" {
				t.Errorf("desired resources (-want, +got):\n%s", diff)
			}
		})
	}
}

// The chart's resource name follows the chart's fullname rules.
func TestFullname(t *testing.T) {
	cases := map[string]struct {
		release, params, want string
	}{
		"ReleaseAndChart":           {release: "a-6bcc0e315135", params: `{"helm":{` + chart + ingressOn + `},` + secret + `}`, want: "a-6bcc0e315135-ghost"},
		"ReleaseHasChart":           {release: "blog-ghost-3e6b06a0b502", params: `{"helm":{` + chart + ingressOn + `},` + secret + `}`, want: "blog-ghost-3e6b06a0b502"},
		"FullnameOverride":          {release: "a-1", params: `{"helm":{` + chart + `,"values":{"ingress":{"enabled":true},"fullnameOverride":"custom"}},` + secret + `}`, want: "custom"},
		"NameOverride":              {release: "a-1", params: `{"helm":{` + chart + `,"values":{"ingress":{"enabled":true},"nameOverride":"web"}},` + secret + `}`, want: "a-1-web"},
		"Truncated":                 {release: strings.Repeat("r", 60), params: `{"helm":{` + chart + ingressOn + `},` + secret + `}`, want: strings.Repeat("r", 60) + "-gh"},
		"TruncatedAtADashIsTrimmed": {release: strings.Repeat("r", 62), params: `{"helm":{` + chart + ingressOn + `},` + secret + `}`, want: strings.Repeat("r", 62)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := runGates(t, xrJSON(gatedLabels, tc.params),
				map[string]*fnv1.Resource{keyHelmRelease: observedRelease(tc.release)})
			gate := got[keyIngressGate]
			if gate == nil {
				t.Fatalf("no ingress gate in %v", names(got))
			}
			if diff := cmp.Diff(map[string]any{"name": tc.want, "namespace": "ghost"}, manifestOf(t, gate)["metadata"]); diff != "" {
				t.Errorf("metadata (-want, +got):\n%s", diff)
			}
		})
	}
}

// Once observed, the gate stays without the label (dropping it would delete
// the Ingress), is observe-only for an XR that may not delete, and the Release
// is kept until the gate is gone.
func TestIngressGateKept(t *testing.T) {
	got := runGates(t, xrJSON(``, `{"managementPolicies":["Create","Observe","Update","LateInitialize"],"helm":{`+chart+`},`+secret+`}`),
		map[string]*fnv1.Resource{
			keyHelmRelease: observedRelease("blog-ghost-3e6b06a0b502"),
			keyIngressGate: observedObject("blog-ghost-6f5e4d3c2b1a", `{"forProvider":{"manifest":{}}}`, `{}`),
		})

	if diff := cmp.Diff([]string{keyHelmRelease, keyIngressGate, keyUsageIngressGate}, names(got)); diff != "" {
		t.Fatalf("desired resources (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff([]any{"Observe"}, policiesOf(t, got[keyIngressGate])); diff != "" {
		t.Errorf("managementPolicies (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff("blog-ghost-3e6b06a0b502", manifestOf(t, got[keyIngressGate])["metadata"].(map[string]any)["name"]); diff != "" {
		t.Errorf("ingress name (-want, +got):\n%s", diff)
	}
	want := map[string]any{
		"apiVersion": "protection.crossplane.io/v1beta1",
		"kind":       "Usage",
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
	}
	if diff := cmp.Diff(want, got[keyUsageIngressGate].GetResource().AsMap()); diff != "" {
		t.Errorf("usage (-want, +got):\n%s", diff)
	}
}

// The volume gate reads the PV from the bound PVC and gates it.
func TestVolumeGate(t *testing.T) {
	xr := xrJSON(gatedLabels, `{"providerConfigName":"uptest","helm":{`+chart+`},`+secret+`}`)
	release := map[string]*fnv1.Resource{keyHelmRelease: observedRelease("a-6bcc0e315135")}

	t.Run("Unbound", func(t *testing.T) {
		got := runGates(t, xr, release)
		if diff := cmp.Diff([]string{keyHelmRelease, keyVolumeClaim}, names(got)); diff != "" {
			t.Fatalf("desired resources (-want, +got):\n%s", diff)
		}
		claim := got[keyVolumeClaim]
		if claim.GetReady() != fnv1.Ready_READY_FALSE {
			t.Errorf("volume claim ready: want READY_FALSE until the PVC is bound, got %v", claim.GetReady())
		}
	})

	t.Run("Bound", func(t *testing.T) {
		observed := map[string]*fnv1.Resource{
			keyHelmRelease: release[keyHelmRelease],
			keyVolumeClaim: observedObject("a-volumeclaim", `{"forProvider":{"manifest":{}}}`,
				`{"atProvider":{"manifest":{"spec":{"volumeName":"pvc-0a1b2c3d"}}}}`),
		}
		got := runGates(t, xr, observed)
		if diff := cmp.Diff([]string{keyHelmRelease, keyVolumeClaim, keyVolumeGate}, names(got)); diff != "" {
			t.Fatalf("desired resources (-want, +got):\n%s", diff)
		}
		claim := got[keyVolumeClaim]
		if claim.GetReady() != fnv1.Ready_READY_TRUE {
			t.Errorf("volume claim ready: want READY_TRUE once bound, got %v", claim.GetReady())
		}
		if diff := cmp.Diff([]any{"Observe"}, policiesOf(t, claim)); diff != "" {
			t.Errorf("claim managementPolicies (-want, +got):\n%s", diff)
		}
		if diff := cmp.Diff(map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolumeClaim",
			"metadata":   map[string]any{"name": "a-6bcc0e315135-ghost", "namespace": "ghost"},
		}, manifestOf(t, claim)); diff != "" {
			t.Errorf("claim manifest (-want, +got):\n%s", diff)
		}
		if got := get(t, claim.GetResource().AsMap(), "spec", "watch"); got != true {
			t.Errorf("claim watch: want true, got %v", got)
		}
		gate := got[keyVolumeGate]
		if diff := cmp.Diff(map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolume",
			"metadata":   map[string]any{"name": "pvc-0a1b2c3d"},
		}, manifestOf(t, gate)); diff != "" {
			t.Errorf("gate manifest (-want, +got):\n%s", diff)
		}
		if diff := cmp.Diff([]any{"Observe", "Delete"}, policiesOf(t, gate)); diff != "" {
			t.Errorf("gate managementPolicies (-want, +got):\n%s", diff)
		}
	})
}

// The volume gate stays without the label (dropping it would delete the PV)
// and is observe-only for an XR that may not delete.
func TestVolumeGateKept(t *testing.T) {
	got := runGates(t, xrJSON(``, `{"managementPolicies":["Create","Observe","Update","LateInitialize"],"helm":{`+chart+`},`+secret+`}`),
		map[string]*fnv1.Resource{
			keyHelmRelease: observedRelease("a-6bcc0e315135"),
			keyVolumeGate: observedObject("a-volumegate",
				`{"forProvider":{"manifest":{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"pvc-0a1b2c3d"}}}}`, `{}`),
		})
	if diff := cmp.Diff([]string{keyHelmRelease, keyVolumeGate}, names(got)); diff != "" {
		t.Fatalf("desired resources (-want, +got):\n%s", diff)
	}
	gate := got[keyVolumeGate]
	if diff := cmp.Diff([]any{"Observe"}, policiesOf(t, gate)); diff != "" {
		t.Errorf("managementPolicies (-want, +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[string]any{"name": "pvc-0a1b2c3d"}, manifestOf(t, gate)["metadata"]); diff != "" {
		t.Errorf("metadata (-want, +got):\n%s", diff)
	}
}
