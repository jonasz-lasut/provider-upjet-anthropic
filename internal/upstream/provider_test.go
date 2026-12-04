// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package upstream

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	exampleTerraformVersion = "crossTF000"
	exampleAPIKey           = "example-api-key"
	otherAPIKey             = "other-api-key"
	failingAPIKey           = "failing-api-key"
	uncheckedOrganization   = "unchecked"

	attributeAPIKey         = "api_key"
	attributeOrganizationID = "organization_id"
)

var pathAPIKey = path.Root(attributeAPIKey)

var exampleProviderSchema = schema.Schema{Attributes: map[string]schema.Attribute{
	attributeAPIKey: schema.StringAttribute{Optional: true},
}}

// countingProvider hands out the number of the Configure call as its resource
// data, and fails for failingAPIKey.
type countingProvider struct {
	provider.Provider

	configures atomic.Int32
}

func (p *countingProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	n := p.configures.Add(1)
	var key string
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, pathAPIKey, &key)...)
	if key == failingAPIKey {
		resp.Diagnostics.AddError("configure failed", "the example provider rejects this API key")
		return
	}
	resp.ResourceData = n
}

func configureRequest(apiKey string) provider.ConfigureRequest {
	return provider.ConfigureRequest{
		TerraformVersion: exampleTerraformVersion,
		Config: tfsdk.Config{
			Schema: exampleProviderSchema,
			Raw: tftypes.NewValue(
				tftypes.Object{AttributeTypes: map[string]tftypes.Type{attributeAPIKey: tftypes.String}},
				map[string]tftypes.Value{attributeAPIKey: tftypes.NewValue(tftypes.String, apiKey)},
			),
		},
	}
}

func TestConfigure(t *testing.T) {
	type step struct {
		apiKey string
		// after is how much time passes after the step.
		after time.Duration
	}
	type args struct {
		steps []step
	}
	type outcome struct {
		// ResourceData is the number of the Configure call that produced the
		// answer, or nil when Configure failed.
		ResourceData any
		Failed       bool
	}
	type want struct {
		outcomes   []outcome
		configures int32
	}

	cases := map[string]struct {
		args args
		want want
	}{
		"SameConfigurationIsConfiguredOnce": {
			args: args{steps: []step{{apiKey: exampleAPIKey}, {apiKey: exampleAPIKey}, {apiKey: exampleAPIKey}}},
			want: want{
				outcomes:   []outcome{{ResourceData: int32(1)}, {ResourceData: int32(1)}, {ResourceData: int32(1)}},
				configures: 1,
			},
		},
		"EachConfigurationIsConfiguredOnce": {
			args: args{steps: []step{{apiKey: exampleAPIKey}, {apiKey: otherAPIKey}, {apiKey: exampleAPIKey}, {apiKey: otherAPIKey}}},
			want: want{
				outcomes:   []outcome{{ResourceData: int32(1)}, {ResourceData: int32(2)}, {ResourceData: int32(1)}, {ResourceData: int32(2)}},
				configures: 2,
			},
		},
		"FailureIsNotKept": {
			args: args{steps: []step{{apiKey: failingAPIKey}, {apiKey: failingAPIKey}, {apiKey: exampleAPIKey}}},
			want: want{
				outcomes:   []outcome{{Failed: true}, {Failed: true}, {ResourceData: int32(3)}},
				configures: 3,
			},
		},
		"ConfigurationInUseIsKept": {
			args: args{steps: []step{
				{apiKey: exampleAPIKey, after: configurationIdleTTL - time.Minute},
				{apiKey: exampleAPIKey, after: configurationIdleTTL - time.Minute},
				{apiKey: otherAPIKey},
				{apiKey: exampleAPIKey},
			}},
			want: want{
				outcomes:   []outcome{{ResourceData: int32(1)}, {ResourceData: int32(1)}, {ResourceData: int32(2)}, {ResourceData: int32(1)}},
				configures: 2,
			},
		},
		"IdleConfigurationIsDropped": {
			args: args{steps: []step{
				{apiKey: exampleAPIKey, after: configurationIdleTTL + time.Minute},
				{apiKey: otherAPIKey},
				{apiKey: exampleAPIKey},
			}},
			want: want{
				outcomes:   []outcome{{ResourceData: int32(1)}, {ResourceData: int32(2)}, {ResourceData: int32(3)}},
				configures: 3,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inner := &countingProvider{}
			now := time.Unix(0, 0)
			wrapped := &wrappedProvider{
				Provider:   inner,
				configured: map[configurationDigest]*configuredProvider{},
				now:        func() time.Time { return now },
			}

			got := want{}
			for _, s := range tc.args.steps {
				resp := &provider.ConfigureResponse{}
				wrapped.Configure(context.Background(), configureRequest(s.apiKey), resp)
				got.outcomes = append(got.outcomes, outcome{ResourceData: resp.ResourceData, Failed: resp.Diagnostics.HasError()})
				now = now.Add(s.after)
			}
			got.configures = inner.configures.Load()

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("Configure() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestConfigureConcurrently(t *testing.T) {
	const reconciles = 32

	inner := &countingProvider{}
	wrapped := Wrap(inner)

	var wg sync.WaitGroup
	for range reconciles {
		wg.Go(func() {
			wrapped.Configure(context.Background(), configureRequest(exampleAPIKey), &provider.ConfigureResponse{})
		})
	}
	wg.Wait()

	if diff := cmp.Diff(int32(1), inner.configures.Load()); diff != "" {
		t.Errorf("number of Configure calls for one configuration (-want +got):\n%s", diff)
	}
}

// TestUpstreamProvider drives the real Anthropic provider the way upjet does,
// through a protocol version 6 server, without a request to the API: the
// organization check is off, and a resource that carries PlaceholderID is
// answered by the guard.
func TestUpstreamProvider(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_PROFILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("ANTHROPIC_CONFIG_DIR", t.TempDir())

	ctx := context.Background()
	server := providerserver.NewProtocol6(NewProvider())()

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema(): %v", err)
	}
	if diff := cmp.Diff([]*tfprotov6.Diagnostic(nil), errorsOf(schemas.Diagnostics)); diff != "" {
		t.Fatalf("GetProviderSchema() diagnostics (-want +got):\n%s", diff)
	}

	config := valueOf(t, schemas.Provider.ValueType(), map[string]tftypes.Value{
		attributeAPIKey:         tftypes.NewValue(tftypes.String, exampleAPIKey),
		attributeOrganizationID: tftypes.NewValue(tftypes.String, uncheckedOrganization),
	})
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: exampleTerraformVersion,
		Config:           dynamicValueOf(t, config),
	})
	if err != nil {
		t.Fatalf("ConfigureProvider(): %v", err)
	}
	if diff := cmp.Diff([]*tfprotov6.Diagnostic(nil), errorsOf(configured.Diagnostics)); diff != "" {
		t.Fatalf("ConfigureProvider() diagnostics (-want +got):\n%s", diff)
	}

	const notFound = "not found"
	want := map[string]string{}
	got := map[string]string{}
	for typeName, resourceSchema := range schemas.ResourceSchemas {
		typ := resourceSchema.ValueType()
		if _, ok := typ.(tftypes.Object).AttributeTypes[identifierAttribute]; !ok {
			continue
		}
		want[typeName] = notFound

		state := valueOf(t, typ, map[string]tftypes.Value{
			identifierAttribute: tftypes.NewValue(tftypes.String, PlaceholderID),
		})
		read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
			TypeName:     typeName,
			CurrentState: dynamicValueOf(t, state),
		})
		switch {
		case err != nil:
			got[typeName] = err.Error()
		case len(errorsOf(read.Diagnostics)) > 0:
			got[typeName] = errorsOf(read.Diagnostics)[0].Summary + ": " + errorsOf(read.Diagnostics)[0].Detail
		default:
			newState, err := read.NewState.Unmarshal(typ)
			if err != nil {
				t.Fatalf("cannot decode the state of %s: %v", typeName, err)
			}
			if newState.IsNull() {
				got[typeName] = notFound
			} else {
				got[typeName] = "state kept"
			}
		}
	}

	if len(want) == 0 {
		t.Fatal("the upstream provider has no resource with an identifier attribute")
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("reading a resource that has not been created (-want +got):\n%s", diff)
	}
}

// valueOf returns an object of the given type whose attributes are null,
// except the given ones.
func valueOf(t *testing.T, typ tftypes.Type, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	object, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatalf("%s is not an object type", typ)
	}
	attributes := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attributeType := range object.AttributeTypes {
		attributes[name] = tftypes.NewValue(attributeType, nil)
	}
	for name, value := range set {
		if _, ok := attributes[name]; !ok {
			t.Fatalf("the schema has no attribute %q", name)
		}
		attributes[name] = value
	}
	return tftypes.NewValue(object, attributes)
}

func dynamicValueOf(t *testing.T, value tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	encoded, err := tfprotov6.NewDynamicValue(value.Type(), value)
	if err != nil {
		t.Fatalf("cannot encode a value: %v", err)
	}
	return &encoded
}

func errorsOf(diagnostics []*tfprotov6.Diagnostic) []*tfprotov6.Diagnostic {
	var errs []*tfprotov6.Diagnostic
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			errs = append(errs, d)
		}
	}
	return errs
}
