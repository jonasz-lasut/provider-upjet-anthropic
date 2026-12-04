// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	xpresource "github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	tjcontroller "github.com/crossplane/upjet/v2/pkg/controller"
	"github.com/crossplane/upjet/v2/pkg/resource"
	diffv1alpha1 "github.com/crossplane/upjet/v2/proto/diff/v1alpha1"
	"github.com/google/go-cmp/cmp"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/upbound/provider-anthropic/config"
	"github.com/upbound/provider-anthropic/internal/clients"
)

// The provider configurations a plan request supplies. Their credentials
// Secret exists nowhere: the offline setup must never need it.
const (
	legacyProviderConfig = `
apiVersion: anthropic.upbound.io/v1beta1
kind: ProviderConfig
metadata:
  name: default
spec:
  credentials:
    source: Secret
    secretRef:
      name: missing-creds
      namespace: upbound-system
      key: credentials
  organizationID: 00000000-0000-0000-0000-000000000000
`
	clusterProviderConfig = `
apiVersion: anthropic.m.upbound.io/v1beta1
kind: ClusterProviderConfig
metadata:
  name: default
spec:
  credentials:
    source: Secret
    secretRef:
      name: missing-creds
      namespace: upbound-system
      key: credentials
  organizationID: 00000000-0000-0000-0000-000000000000
`
)

// fixtureUID is the UID of a manifest that has none. The reconciler names the
// usage of a provider configuration after it.
const fixtureUID = "00000000-0000-0000-0000-000000000001"

// A diffHarness judges a managed resource the two ways the provider does: with
// the diff gRPC server, which is what a client of `internal diff-server` sees,
// and with the Observe of the reconciler, which decides whether the provider
// calls Update. Both run offline, on the state recorded in status.atProvider.
type diffHarness struct {
	providers []*ujconfig.Provider
	scheme    *runtime.Scheme
	plans     diffv1alpha1.PlanServiceClient
}

func newDiffHarness(t *testing.T) *diffHarness {
	t.Helper()
	ctx := context.Background()
	clusterProvider, err := config.GetProvider(ctx)
	if err != nil {
		t.Fatalf("cannot initialize the cluster-scoped provider configuration: %v", err)
	}
	namespacedProvider, err := config.GetProviderNamespaced(ctx)
	if err != nil {
		t.Fatalf("cannot initialize the namespaced provider configuration: %v", err)
	}
	server, scheme, err := newDiffServer(logging.NewNopLogger(), clusterProvider, namespacedProvider)
	if err != nil {
		t.Fatalf("cannot initialize the diff gRPC server: %v", err)
	}

	// macOS limits a socket path to 104 bytes, which t.TempDir can exceed.
	dir, err := os.MkdirTemp("", "diff")
	if err != nil {
		t.Fatalf("cannot create the socket directory: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) }) //nolint:errcheck // best effort cleanup of a temporary directory
	socket := filepath.Join(dir, "diff.sock")

	serveCtx, cancel := context.WithCancel(ctx)
	served := make(chan error, 1)
	go func() { served <- server.Serve(serveCtx, "unix", socket, scheme) }()
	t.Cleanup(func() {
		cancel()
		if err := <-served; err != nil {
			t.Errorf("the diff gRPC server failed: %v", err)
		}
	})

	conn, err := grpc.NewClient("unix://"+socket, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("cannot connect to the diff gRPC server: %v", err)
	}
	t.Cleanup(func() { conn.Close() }) //nolint:errcheck // the test is over
	return &diffHarness{
		providers: []*ujconfig.Provider{clusterProvider, namespacedProvider},
		scheme:    scheme,
		plans:     diffv1alpha1.NewPlanServiceClient(conn),
	}
}

// plan asks the diff gRPC server for the plan that takes actual to desired.
// An empty actual manifest is a resource that doesn't exist yet.
func (h *diffHarness) plan(t *testing.T, desired, actual string, store ...string) (*diffv1alpha1.PlanResponse, error) {
	t.Helper()
	request := &diffv1alpha1.PlanRequest{
		DesiredResource: asStruct(t, desired),
		ActualResource:  asStruct(t, actual),
	}
	for _, manifest := range store {
		request.KubernetesObjectStore = append(request.KubernetesObjectStore, asStruct(t, manifest))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return h.plans.Plan(ctx, request, grpc.WaitForReady(true))
}

// pendingUpdate runs the Observe of the reconciler on the state recorded in
// the manifest and returns the attributes the provider would update. It is
// empty for a resource the reconciler leaves alone.
//
// Observe late-initializes the resource it is given, so the resource is
// observed twice: as the manifest has it, and with the spec the provider would
// save after the first pass.
func (h *diffHarness) pendingUpdate(t *testing.T, manifest string, store ...string) []string {
	t.Helper()
	ctx := context.Background()
	managed := h.managed(t, manifest)
	if managed.GetUID() == "" {
		managed.SetUID(fixtureUID)
	}
	terraformed, ok := managed.(resource.Terraformed)
	if !ok {
		t.Fatalf("%T is not a Terraformed resource", managed)
	}
	provider, cfg := h.resourceConfig(t, terraformed)

	objects := make([]client.Object, 0, len(store))
	for _, m := range store {
		objects = append(objects, h.object(t, m))
	}
	trackers := tjcontroller.NewOperationStore(logging.NewNopLogger())
	connector := tjcontroller.NewTerraformPluginFrameworkConnector(
		fake.NewClientBuilder().WithScheme(h.scheme).WithObjects(objects...).Build(),
		clients.OfflineTerraformSetupBuilder(provider.TerraformPluginFrameworkProvider),
		cfg, trackers,
		tjcontroller.WithTerraformPluginFrameworkLogger(logging.NewNopLogger()),
		tjcontroller.WithTerraformPluginFrameworkObservationMode(tjcontroller.UseLocalState),
		tjcontroller.WithTerraformPluginFrameworkManagementPolicies(true),
	)
	var schema fwresource.SchemaResponse
	cfg.TerraformPluginFrameworkResource.Schema(ctx, fwresource.SchemaRequest{}, &schema)
	typ := schema.Schema.Type().TerraformType(ctx)

	for _, pass := range []string{"as saved", "after late initialization"} {
		external, err := connector.Connect(ctx, managed)
		if err != nil {
			t.Fatalf("Connect() %s: %v", pass, err)
		}
		observation, err := external.Observe(ctx, managed)
		if err != nil {
			t.Fatalf("Observe() %s: %v", pass, err)
		}
		if !observation.ResourceExists {
			t.Fatalf("Observe() %s: the manifest records no external resource", pass)
		}
		if observation.ResourceUpToDate {
			continue
		}

		plan, err := tjcontroller.TerraformPluginFrameworkPlanResponse(external)
		if err != nil {
			t.Fatalf("cannot get the plan of the last Observe: %v", err)
		}
		planned, err := plan.PlannedState.Unmarshal(typ)
		if err != nil {
			t.Fatalf("cannot decode the planned state: %v", err)
		}
		prior, err := trackers.Tracker(terraformed).GetFrameworkTFState().Unmarshal(typ)
		if err != nil {
			t.Fatalf("cannot decode the prior state: %v", err)
		}
		_, _, diffs, err := tjcontroller.NormalizedDiff(prior, planned)
		if err != nil {
			t.Fatalf("cannot compare the prior and the planned state: %v", err)
		}
		return append([]string{"the reconciler would update the resource " + pass}, attributeChanges(diffs)...)
	}
	return nil
}

// attributeChanges renders the attributes a plan sets or unsets, innermost
// only. A value known only after the apply isn't a change.
func attributeChanges(diffs []tftypes.ValueDiff) []string {
	var changes []string
	for _, d := range diffs {
		if d.Path == nil || len(d.Path.Steps()) == 0 || d.Value1 == nil || !d.Value1.IsKnown() {
			continue
		}
		if d.Value1.IsNull() && (d.Value2 == nil || d.Value2.IsNull()) {
			continue
		}
		if hasDiffBelow(d.Path, diffs) {
			continue
		}
		changes = append(changes, fmt.Sprintf("%s: %s -> %s", d.Path, renderTerraformValue(d.Value2), renderTerraformValue(d.Value1)))
	}
	sort.Strings(changes)
	return changes
}

func hasDiffBelow(p *tftypes.AttributePath, diffs []tftypes.ValueDiff) bool {
	prefix := p.String()
	for _, d := range diffs {
		if d.Path == nil {
			continue
		}
		if other := d.Path.String(); len(other) > len(prefix) && strings.HasPrefix(other, prefix) {
			return true
		}
	}
	return false
}

func renderTerraformValue(v *tftypes.Value) string {
	if v == nil || v.IsNull() {
		return "<unset>"
	}
	return v.String()
}

// resourceConfig returns the provider configuration that generated the kind of
// the given resource, and the kind's resource configuration.
func (h *diffHarness) resourceConfig(t *testing.T, terraformed resource.Terraformed) (*ujconfig.Provider, *ujconfig.Resource) {
	t.Helper()
	group := terraformed.GetObjectKind().GroupVersionKind().Group
	for _, provider := range h.providers {
		if !strings.HasSuffix(group, "."+provider.RootGroup) {
			continue
		}
		if cfg, ok := provider.Resources[terraformed.GetTerraformResourceType()]; ok {
			return provider, cfg
		}
	}
	t.Fatalf("no resource configuration for %s", terraformed.GetObjectKind().GroupVersionKind())
	return nil, nil
}

func (h *diffHarness) managed(t *testing.T, manifest string) xpresource.Managed {
	t.Helper()
	managed, ok := h.object(t, manifest).(xpresource.Managed)
	if !ok {
		t.Fatalf("the manifest is not a managed resource:\n%s", manifest)
	}
	return managed
}

// object decodes a manifest into the Go type the scheme has for its kind.
func (h *diffHarness) object(t *testing.T, manifest string) client.Object {
	t.Helper()
	u := &unstructured.Unstructured{}
	if err := yaml.Unmarshal([]byte(manifest), &u.Object); err != nil {
		t.Fatalf("cannot decode the manifest: %v", err)
	}
	typed, err := h.scheme.New(u.GroupVersionKind())
	if err != nil {
		t.Fatalf("cannot create a %s: %v", u.GroupVersionKind(), err)
	}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, typed); err != nil {
		t.Fatalf("cannot convert the manifest to a %T: %v", typed, err)
	}
	object, ok := typed.(client.Object)
	if !ok {
		t.Fatalf("%T is not a client.Object", typed)
	}
	object.GetObjectKind().SetGroupVersionKind(u.GroupVersionKind())
	return object
}

// collectionIndex matches the index of a collection element in a field path.
// A set element is indexed by a hash of its content, so indices are rendered
// as [*].
var collectionIndex = regexp.MustCompile(`\[\d+\]`)

// renderChanges renders the changes of a plan as field to
// "actual -> planned". With declaredOnly it leaves out the values the
// Terraform provider plans for fields the desired resource doesn't set.
func renderChanges(response *diffv1alpha1.PlanResponse, declaredOnly bool) map[string]string {
	changes := map[string]string{}
	for _, c := range response.GetChanges() {
		if declaredOnly && c.GetOrigin() != diffv1alpha1.Origin_ORIGIN_DESIRED_STATE {
			continue
		}
		change := renderFieldValue(c.GetActual()) + " -> " + renderFieldValue(c.GetPlanned())
		if c.GetRequiresReplace() {
			change += " (requires replace)"
		}
		changes[collectionIndex.ReplaceAllString(c.GetField(), "[*]")] = change
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}

func renderFieldValue(v *diffv1alpha1.FieldValue) string {
	switch {
	case v == nil:
		return "<unset>"
	case v.GetValue() != nil:
		if number, ok := v.GetValue().AsInterface().(float64); ok {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}
		return fmt.Sprintf("%v", v.GetValue().AsInterface())
	default:
		return v.GetAbsence().String()
	}
}

// asStruct converts a manifest into the protobuf Struct a plan request holds.
// An empty manifest converts to nil.
func asStruct(t *testing.T, manifest string) *structpb.Struct {
	t.Helper()
	if strings.TrimSpace(manifest) == "" {
		return nil
	}
	encoded, err := yaml.ToJSON([]byte(manifest))
	if err != nil {
		t.Fatalf("cannot convert the manifest to JSON: %v", err)
	}
	s := &structpb.Struct{}
	if err := s.UnmarshalJSON(encoded); err != nil {
		t.Fatalf("cannot convert the manifest to a protobuf Struct: %v", err)
	}
	return s
}

func readManifest(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("cannot read %s: %v", path, err)
	}
	return string(content)
}

// observedFixture reads a manifest from testdata/observed. Its first document
// is the managed resource. The others are what the resource reads from the
// cluster, such as a Secret, and are returned with the provider
// configurations.
func observedFixture(t *testing.T, name string) (resource string, store []string) {
	t.Helper()
	documents := documentSeparator.Split(readManifest(t, filepath.Join("testdata", "observed", name+".yaml")), -1)
	return documents[0], append(providerConfigs(), documents[1:]...)
}

// TestObservedResourcesAreUpToDate plans every manifest in testdata/observed
// against itself. Each one is a managed resource as the provider left it once
// it was Ready and Synced, so a plan that changes anything is a diff the
// provider would apply on every reconcile.
//
// To add one, save `kubectl get <kind> <name> -o yaml` of a settled resource
// there, without the fields the API server adds.
func TestObservedResourcesAreUpToDate(t *testing.T) {
	h := newDiffHarness(t)
	fixtures, err := filepath.Glob(filepath.Join("testdata", "observed", "*.yaml"))
	if err != nil {
		t.Fatalf("cannot list the observed manifests: %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("testdata/observed has no manifests")
	}
	for _, path := range fixtures {
		name := strings.TrimSuffix(filepath.Base(path), ".yaml")
		t.Run(name, func(t *testing.T) {
			manifest, store := observedFixture(t, name)

			if diff := cmp.Diff([]string(nil), h.pendingUpdate(t, manifest, store...)); diff != "" {
				t.Errorf("reconciler: unexpected update of a settled resource, -want +got:\n%s", diff)
			}

			response, err := h.plan(t, manifest, manifest, store...)
			if err != nil {
				t.Fatalf("diff server: cannot plan: %v", err)
			}
			if diff := cmp.Diff(diffv1alpha1.Action_ACTION_NO_OP.String(), response.GetAction().String()); diff != "" {
				t.Errorf("diff server: unexpected plan action, -want +got:\n%s\nfull response: %s", diff, protojson.Format(response))
			}
			if diff := cmp.Diff(map[string]string(nil), renderChanges(response, false)); diff != "" {
				t.Errorf("diff server: unexpected changes, -want +got:\n%s", diff)
			}
		})
	}
}

// A namespaced resource that uses a cluster-scoped provider configuration
// from a namespace of its own.
const namespacedVault = `
apiVersion: managedagents.anthropic.m.upbound.io/v1alpha1
kind: Vault
metadata:
  name: example-vault
  namespace: team-a
spec:
  forProvider:
    deletionProtection: false
    displayName: example-vault
  providerConfigRef:
    kind: ClusterProviderConfig
    name: default
`

// The Secret of the vault credential fixture, and the same Secret with
// "rotated-token" as its token.
const (
	fixtureToken = "token: UkVQTEFDRV9XSVRIX01DUF9CRUFSRVJfVE9LRU4="
	rotatedToken = "token: cm90YXRlZC10b2tlbg=="
)

// TestDiffServerPlan plans changes to the resources in testdata/observed
// through the diff gRPC server.
func TestDiffServerPlan(t *testing.T) {
	h := newDiffHarness(t)
	agent, agentStore := observedFixture(t, "agent")
	memory, memoryStore := observedFixture(t, "memorystorememory")
	credential, credentialStore := observedFixture(t, "vaultcredential")
	rotatedStore := make([]string, len(credentialStore))
	for i, manifest := range credentialStore {
		rotatedStore[i] = strings.Replace(manifest, fixtureToken, rotatedToken, 1)
	}

	type args struct {
		desired string
		actual  string
		store   []string
	}
	type want struct {
		action  diffv1alpha1.Action
		changes map[string]string
		code    codes.Code
		message string
	}
	cases := map[string]struct {
		args args
		want want
	}{
		"CreateWithClusterProviderConfig": {
			args: args{desired: namespacedVault, store: []string{clusterProviderConfig}},
			want: want{
				action: diffv1alpha1.Action_ACTION_CREATE,
				changes: map[string]string{
					"spec.forProvider.deletionProtection": "<unset> -> false",
					"spec.forProvider.displayName":        "<unset> -> example-vault",
				},
			},
		},
		"UpdateInPlace": {
			args: args{
				desired: strings.Replace(agent, "description: Example agent for E2E testing.", "description: Another description.", 1),
				actual:  agent,
				store:   agentStore,
			},
			want: want{
				action:  diffv1alpha1.Action_ACTION_UPDATE,
				changes: map[string]string{"spec.forProvider.description": "Example agent for E2E testing. -> Another description."},
			},
		},
		"ReplaceInAnotherMemoryStore": {
			args: args{
				desired: strings.Replace(memory, "memoryStoreId: memstore_01Example", "memoryStoreId: memstore_02Example", 1),
				actual:  memory,
				store:   memoryStore,
			},
			want: want{
				action:  diffv1alpha1.Action_ACTION_REPLACE,
				changes: map[string]string{"spec.forProvider.memoryStoreId": "memstore_01Example000000000000005 -> memstore_02Example000000000000005 (requires replace)"},
			},
		},
		// The API never returns the token, so the change shows as another
		// number derived from it. The field has the name Terraform gives it.
		"RotatedSecret": {
			args: args{desired: credential, actual: credential, store: rotatedStore},
			want: want{
				action:  diffv1alpha1.Action_ACTION_UPDATE,
				changes: map[string]string{"spec.forProvider.auth.staticBearer.tokenWoVersion": "103729320671190 -> 192881123793455"},
			},
		},
		"MissingProviderConfig": {
			args: args{desired: namespacedVault},
			want: want{code: codes.Internal, message: "cannot get referenced ProviderConfig"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			response, err := h.plan(t, tc.args.desired, tc.args.actual, tc.args.store...)
			if diff := cmp.Diff(tc.want.code.String(), status.Code(err).String()); diff != "" {
				t.Fatalf("Plan(...): unexpected status code, -want +got:\n%s\nerror: %v", diff, err)
			}
			if err != nil {
				if !strings.Contains(status.Convert(err).Message(), tc.want.message) {
					t.Errorf("Plan(...): the error %q doesn't contain %q", status.Convert(err).Message(), tc.want.message)
				}
				return
			}
			if diff := cmp.Diff(tc.want.action.String(), response.GetAction().String()); diff != "" {
				t.Errorf("Plan(...): unexpected action, -want +got:\n%s", diff)
			}
			// A create also plans the defaults of the Terraform provider,
			// which a new release of it may change.
			declaredOnly := tc.args.actual == ""
			if diff := cmp.Diff(tc.want.changes, renderChanges(response, declaredOnly)); diff != "" {
				t.Errorf("Plan(...): unexpected changes, -want +got:\n%s\nfull response: %s", diff, protojson.Format(response))
			}
		})
	}
}

// providerConfigs returns the provider configurations the examples reference,
// in both kinds.
func providerConfigs() []string {
	names := []string{"default", "admin", "admin-federation", "enterprise-admin"}
	manifests := make([]string, 0, 2*len(names))
	for _, name := range names {
		manifests = append(manifests,
			strings.ReplaceAll(legacyProviderConfig, "name: default", "name: "+name),
			strings.ReplaceAll(clusterProviderConfig, "name: default", "name: "+name),
		)
	}
	return manifests
}

// withDefaultProviderConfig returns the manifest of a managed resource with
// the provider configuration reference the API server defaults it to.
func withDefaultProviderConfig(t *testing.T, u *unstructured.Unstructured) string {
	t.Helper()
	if _, found, _ := unstructured.NestedMap(u.Object, "spec", "providerConfigRef"); !found {
		reference := map[string]any{"name": "default"}
		if strings.Contains(u.GroupVersionKind().Group, ".m.") {
			reference["kind"] = "ClusterProviderConfig"
		}
		if err := unstructured.SetNestedMap(u.Object, reference, "spec", "providerConfigRef"); err != nil {
			t.Fatalf("cannot default the provider configuration reference: %v", err)
		}
	}
	encoded, err := u.MarshalJSON()
	if err != nil {
		t.Fatalf("cannot encode %s: %v", u.GetName(), err)
	}
	return string(encoded)
}

var documentSeparator = regexp.MustCompile(`(?m)^---\s*$`)

// TestExamplesPlanAsCreate plans every managed resource in examples/ as a
// resource that doesn't exist yet. The other objects of an example file, such
// as the Secret a resource reads, are supplied with the request.
func TestExamplesPlanAsCreate(t *testing.T) {
	h := newDiffHarness(t)
	files, err := filepath.Glob(filepath.Join("..", "..", "examples", "*", "*", "v1alpha1", "*.yaml"))
	if err != nil {
		t.Fatalf("cannot list the examples: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no examples found")
	}
	for _, file := range files {
		var resources, others []string
		for _, document := range documentSeparator.Split(readManifest(t, file), -1) {
			if strings.TrimSpace(document) == "" {
				continue
			}
			u := &unstructured.Unstructured{}
			if err := yaml.Unmarshal([]byte(document), &u.Object); err != nil {
				t.Fatalf("%s: cannot decode a document: %v", file, err)
			}
			if len(u.Object) == 0 {
				continue
			}
			if !strings.HasSuffix(u.GroupVersionKind().Group, "upbound.io") {
				others = append(others, document)
				continue
			}
			resources = append(resources, withDefaultProviderConfig(t, u))
		}
		scope := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(file))))
		for i, manifest := range resources {
			name := fmt.Sprintf("%s/%s/%d", scope, strings.TrimSuffix(filepath.Base(file), ".yaml"), i)
			t.Run(name, func(t *testing.T) {
				response, err := h.plan(t, manifest, "", append(providerConfigs(), others...)...)
				if err != nil {
					t.Fatalf("cannot plan: %v", err)
				}
				if diff := cmp.Diff(diffv1alpha1.Action_ACTION_CREATE.String(), response.GetAction().String()); diff != "" {
					t.Errorf("unexpected plan action, -want +got:\n%s", diff)
				}
			})
		}
	}
}
