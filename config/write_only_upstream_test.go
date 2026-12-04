// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/upbound/provider-anthropic/internal/upstream"
)

const (
	vaultCredential = "anthropic_beta_vault_credential"

	exampleVaultID      = "vlt_example"
	exampleCredentialID = "vcrd_example"
	exampleDisplayName  = "example"
	exampleServerURL    = "https://mcp.example.com/mcp"

	createCredential = "POST /v1/vaults/" + exampleVaultID + "/credentials"
	updateCredential = createCredential + "/" + exampleCredentialID

	credentialResponse = `{
		"id": "` + exampleCredentialID + `",
		"type": "vault_credential",
		"vault_id": "` + exampleVaultID + `",
		"display_name": %q,
		"metadata": {},
		"auth": {"type": "static_bearer", "mcp_server_url": "` + exampleServerURL + `"},
		"created_at": "2026-01-01T00:00:00Z",
		"updated_at": "2026-01-01T00:00:00Z",
		"archived_at": null
	}`
)

// upstreamServer is the real Anthropic provider behind the protocol upjet
// speaks to it, configured to send its requests to baseURL.
func upstreamServer(t *testing.T, baseURL string) (tfprotov6.ProviderServer, *tfprotov6.GetProviderSchemaResponse) {
	t.Helper()
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_PROFILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("ANTHROPIC_CONFIG_DIR", t.TempDir())

	ctx := context.Background()
	server := providerserver.NewProtocol6(upstream.NewProvider())()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema(): %v", err)
	}
	failOnErrors(t, "GetProviderSchema()", schemas.Diagnostics)

	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.11.0",
		Config: dynamicValue(t, terraformValue(t, schemas.Provider.ValueType(), map[string]any{
			"api_key":         "sk-ant-example",
			"organization_id": "unchecked",
			"base_url":        baseURL,
		})),
	})
	if err != nil {
		t.Fatalf("ConfigureProvider(): %v", err)
	}
	failOnErrors(t, "ConfigureProvider()", configured.Diagnostics)
	return server, schemas
}

func failOnErrors(t *testing.T, call string, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s: %s", call, d.Summary, d.Detail)
		}
	}
}

// terraformValue converts a Terraform configuration map the way upjet does,
// except that it rejects a key the schema doesn't have, which upjet drops.
func terraformValue(t *testing.T, typ tftypes.Type, configuration map[string]any) tftypes.Value {
	t.Helper()
	encoded, err := json.Marshal(configuration)
	if err != nil {
		t.Fatalf("cannot encode %v: %v", configuration, err)
	}
	value, err := tftypes.ValueFromJSONWithOpts(encoded, typ, tftypes.ValueFromJSONOpts{}) //nolint:staticcheck // the conversion upjet uses
	if err != nil {
		t.Fatalf("the upstream schema rejects %s: %v", encoded, err)
	}
	return value
}

func dynamicValue(t *testing.T, value tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	encoded, err := tfprotov6.NewDynamicValue(value.Type(), value)
	if err != nil {
		t.Fatalf("cannot encode a value: %v", err)
	}
	return &encoded
}

// An upstreamWriteOnly is a write-only attribute of the upstream schema.
// inList tells, per path element before the last, whether it is a list.
type upstreamWriteOnly struct {
	path   []string
	inList []bool
	typ    tftypes.Type
}

func upstreamWriteOnlyAttributes(block *tfprotov6.SchemaBlock, parent upstreamWriteOnly) []upstreamWriteOnly {
	found := writeOnlyAmong(block.Attributes, parent)
	for _, nested := range block.BlockTypes {
		isList := nested.Nesting != tfprotov6.SchemaNestedBlockNestingModeSingle && nested.Nesting != tfprotov6.SchemaNestedBlockNestingModeGroup
		found = append(found, upstreamWriteOnlyAttributes(nested.Block, parent.child(nested.TypeName, isList))...)
	}
	return found
}

func writeOnlyAmong(attributes []*tfprotov6.SchemaAttribute, parent upstreamWriteOnly) []upstreamWriteOnly {
	var found []upstreamWriteOnly
	for _, attribute := range attributes {
		if attribute.WriteOnly {
			found = append(found, upstreamWriteOnly{
				path:   append(append([]string(nil), parent.path...), attribute.Name),
				inList: parent.inList,
				typ:    attribute.Type,
			})
		}
		if attribute.NestedType != nil {
			isList := attribute.NestedType.Nesting != tfprotov6.SchemaObjectNestingModeSingle
			found = append(found, writeOnlyAmong(attribute.NestedType.Attributes, parent.child(attribute.Name, isList))...)
		}
	}
	return found
}

func (a upstreamWriteOnly) child(name string, isList bool) upstreamWriteOnly {
	return upstreamWriteOnly{
		path:   append(append([]string(nil), a.path...), name),
		inList: append(append([]bool(nil), a.inList...), isList),
	}
}

// exposedConfiguration is a Terraform configuration as upjet builds it from a
// managed resource: the secret is under the name the Crossplane API has for it.
func (a upstreamWriteOnly) exposedConfiguration(t *testing.T) map[string]any {
	t.Helper()
	var secret any
	switch {
	case a.typ.Is(tftypes.String):
		secret = exampleToken
	case a.typ.Is(tftypes.Map{ElementType: tftypes.String}):
		secret = map[string]any{"authorization": exampleHeader}
	default:
		t.Fatalf("%s has type %s, which this test cannot give a value", strings.Join(a.path, "."), a.typ)
	}
	last := len(a.path) - 1
	node := map[string]any{strings.TrimSuffix(a.path[last], writeOnlySuffix): secret}
	for i := last - 1; i >= 0; i-- {
		if a.inList[i] {
			node = map[string]any{a.path[i]: []any{node}}
			continue
		}
		node = map[string]any{a.path[i]: node}
	}
	return node
}

func (a upstreamWriteOnly) versionPath() *tftypes.AttributePath {
	path := tftypes.NewAttributePath()
	last := len(a.path) - 1
	for i, name := range a.path[:last] {
		path = path.WithAttributeName(name)
		if a.inList[i] {
			path = path.WithElementKeyInt(0)
		}
	}
	return path.WithAttributeName(a.path[last] + versionSuffix)
}

// exposure describes how the provider configuration treats the attribute,
// with the real upstream schema as the judge of what the injector produces.
func (a upstreamWriteOnly) exposure(t *testing.T, r *ujconfig.Resource, typ tftypes.Type) string {
	t.Helper()
	terraformPath := strings.Join(a.path, ".")
	exposedPath := strings.TrimSuffix(terraformPath, writeOnlySuffix)

	secret := ujconfig.GetSchema(r.TerraformResource, exposedPath)
	version := ujconfig.GetSchema(r.TerraformResource, exposedPath+versionSuffix)
	switch {
	case ujconfig.GetSchema(r.TerraformResource, terraformPath) != nil:
		return "exposed under its Terraform name"
	case secret == nil || !secret.Sensitive:
		return "not a secret reference"
	case version == nil || version.Optional || !version.Computed:
		return "version is not observed only"
	case r.TerraformConfigurationInjector == nil:
		return "no configuration injector"
	}

	configuration := a.exposedConfiguration(t)
	if err := r.TerraformConfigurationInjector(nil, configuration); err != nil {
		return err.Error()
	}
	stamped, _, err := tftypes.WalkAttributePath(terraformValue(t, typ, configuration), a.versionPath())
	if err != nil {
		return err.Error()
	}
	if value, ok := stamped.(tftypes.Value); !ok || value.IsNull() {
		return "no version in the configuration"
	}
	return exposedWithVersion
}

const exposedWithVersion = "secret reference with a derived version"

// TestUpstreamWriteOnlyAttributes fails when the upstream provider has a
// write-only attribute that WriteOnlySecrets doesn't handle, for example one
// that an upgrade adds without a version next to it.
func TestUpstreamWriteOnlyAttributes(t *testing.T) {
	_, schemas := upstreamServer(t, "http://127.0.0.1:0")
	pc, err := GetProvider(context.Background())
	if err != nil {
		t.Fatalf("GetProvider(): %v", err)
	}

	want := map[string]string{}
	got := map[string]string{}
	for typeName, r := range pc.Resources {
		resourceSchema, ok := schemas.ResourceSchemas[typeName]
		if !ok {
			t.Fatalf("the upstream provider has no resource %s", typeName)
		}
		for _, attribute := range upstreamWriteOnlyAttributes(resourceSchema.Block, upstreamWriteOnly{}) {
			key := typeName + ": " + strings.Join(attribute.path, ".")
			want[key] = exposedWithVersion
			got[key] = attribute.exposure(t, r, resourceSchema.ValueType())
		}
	}

	if len(want) == 0 {
		t.Fatal("the upstream provider has no write-only attribute in a generated resource")
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("write-only attributes of the upstream provider (-want +got):\n%s", diff)
	}
}

type apiCall struct {
	Request string
	Token   string
}

// credentialAPI answers every request with a static bearer credential and
// records what it was asked.
type credentialAPI struct {
	calls       []apiCall
	displayName string
}

func (a *credentialAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DisplayName *string `json:"display_name"`
		Auth        struct {
			Token string `json:"token"`
		} `json:"auth"`
	}
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if body.DisplayName != nil {
		a.displayName = *body.DisplayName
	}
	a.calls = append(a.calls, apiCall{Request: r.Method + " " + r.URL.Path, Token: body.Auth.Token})

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, credentialResponse, a.displayName)
}

// proposedState is the prior state with every value the configuration sets.
func proposedState(prior, configuration tftypes.Value) tftypes.Value {
	if configuration.IsNull() {
		return prior
	}
	if !configuration.Type().Is(tftypes.Object{}) || prior.IsNull() {
		return configuration
	}
	var before, configured map[string]tftypes.Value
	if prior.As(&before) != nil || configuration.As(&configured) != nil {
		return configuration
	}
	proposed := make(map[string]tftypes.Value, len(configured))
	for name, value := range configured {
		proposed[name] = proposedState(before[name], value)
	}
	return tftypes.NewValue(configuration.Type(), proposed)
}

// TestWriteOnlySecretReachesAPI plans and applies a vault credential through
// the real upstream provider, with configurations that went through the
// injector, and checks what arrives at the API.
func TestWriteOnlySecretReachesAPI(t *testing.T) {
	ctx := context.Background()
	api := &credentialAPI{}
	apiServer := httptest.NewServer(api)
	t.Cleanup(apiServer.Close)

	server, schemas := upstreamServer(t, apiServer.URL)
	typ := schemas.ResourceSchemas[vaultCredential].ValueType()

	pc, err := GetProvider(ctx)
	if err != nil {
		t.Fatalf("GetProvider(): %v", err)
	}
	injector := pc.Resources[vaultCredential].TerraformConfigurationInjector

	configuration := func(t *testing.T, token, displayName string) tftypes.Value {
		t.Helper()
		params := map[string]any{
			"vault_id":     exampleVaultID,
			"display_name": displayName,
			"auth": map[string]any{"static_bearer": map[string]any{
				"mcp_server_url": exampleServerURL,
				"token":          token,
			}},
		}
		if err := injector(nil, params); err != nil {
			t.Fatalf("TerraformConfigurationInjector(...): %v", err)
		}
		return terraformValue(t, typ, params)
	}

	reconcile := func(t *testing.T, prior, config tftypes.Value) tftypes.Value {
		t.Helper()
		plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName:         vaultCredential,
			PriorState:       dynamicValue(t, prior),
			ProposedNewState: dynamicValue(t, proposedState(prior, config)),
			Config:           dynamicValue(t, config),
		})
		if err != nil {
			t.Fatalf("PlanResourceChange(): %v", err)
		}
		failOnErrors(t, "PlanResourceChange()", plan.Diagnostics)
		planned, err := plan.PlannedState.Unmarshal(typ)
		if err != nil {
			t.Fatalf("cannot decode the planned state: %v", err)
		}
		if planned.Equal(prior) {
			return prior
		}
		applied, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
			TypeName:       vaultCredential,
			PriorState:     dynamicValue(t, prior),
			PlannedState:   plan.PlannedState,
			Config:         dynamicValue(t, config),
			PlannedPrivate: plan.PlannedPrivate,
		})
		if err != nil {
			t.Fatalf("ApplyResourceChange(): %v", err)
		}
		failOnErrors(t, "ApplyResourceChange()", applied.Diagnostics)
		state, err := applied.NewState.Unmarshal(typ)
		if err != nil {
			t.Fatalf("cannot decode the new state: %v", err)
		}
		return state
	}

	type args struct {
		token       string
		displayName string
	}
	type want struct {
		calls []apiCall
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"ChangedSecret": {
			reason: "A changed secret is sent in an update.",
			args:   args{token: rotatedToken, displayName: exampleDisplayName},
			want:   want{calls: []apiCall{{Request: updateCredential, Token: rotatedToken}}},
		},
		"AnotherChange": {
			reason: "An update for another reason doesn't send an unchanged secret.",
			args:   args{token: exampleToken, displayName: "renamed"},
			want:   want{calls: []apiCall{{Request: updateCredential}}},
		},
		"NoChange": {
			reason: "An unchanged configuration is not a difference, so nothing is sent.",
			args:   args{token: exampleToken, displayName: exampleDisplayName},
			want:   want{},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			*api = credentialAPI{}
			created := reconcile(t, tftypes.NewValue(typ, nil), configuration(t, exampleToken, exampleDisplayName))
			if diff := cmp.Diff([]apiCall{{Request: createCredential, Token: exampleToken}}, api.calls); diff != "" {
				t.Fatalf("\ncreating the credential: -want, +got:\n%s", diff)
			}

			api.calls = nil
			reconcile(t, created, configuration(t, tc.args.token, tc.args.displayName))
			if diff := cmp.Diff(tc.want.calls, api.calls); diff != "" {
				t.Errorf("\n%s\n-want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}
