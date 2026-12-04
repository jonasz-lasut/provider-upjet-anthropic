// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package clients

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	namespacedv1beta1 "github.com/upbound/provider-anthropic/apis/namespaced/v1beta1"
	"github.com/upbound/provider-anthropic/internal/upstream"
)

const uncheckedOrganization = "unchecked"

// TestConfigurationConfiguresUpstream hands the configuration that
// buildConfiguration produces to the real Anthropic provider, encoded the way
// upjet encodes it. upjet drops a key the provider schema does not have, so a
// renamed upstream argument would otherwise go unnoticed: the test first
// checks that every key is an argument of the provider. The organization
// check is off, so no request reaches the API.
func TestConfigurationConfiguresUpstream(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_PROFILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("ANTHROPIC_CONFIG_DIR", t.TempDir())

	type args struct {
		creds    credentials
		settings namespacedv1beta1.AnthropicSettings
	}
	type want struct {
		unknownKeys []string
		errors      []string
	}

	cases := map[string]struct {
		args args
		want want
	}{
		"APIKey": {
			args: args{
				creds:    credentials{APIKey: exampleAPIKey},
				settings: namespacedv1beta1.AnthropicSettings{OrganizationID: uncheckedOrganization},
			},
		},
		"AuthTokenWithBaseURLAndBetas": {
			args: args{
				creds: credentials{AuthToken: exampleAuthToken},
				settings: namespacedv1beta1.AnthropicSettings{
					OrganizationID: uncheckedOrganization,
					BaseURL:        new("https://anthropic.example.org"),
					Betas:          []string{"beta-a", "beta-b"},
				},
			},
		},
		"WorkspaceNeedsTheOrganizationCheck": {
			args: args{
				creds: credentials{APIKey: exampleAPIKey},
				settings: namespacedv1beta1.AnthropicSettings{
					OrganizationID: uncheckedOrganization,
					WorkspaceID:    new("wrkspc_example"),
				},
			},
			want: want{errors: []string{"workspace_id needs the organization check"}},
		},
		"ProfileThatDoesNotExist": {
			args: args{
				settings: namespacedv1beta1.AnthropicSettings{
					OrganizationID: uncheckedOrganization,
					Profile:        new("federation"),
				},
			},
			want: want{errors: []string{"Cannot load auth profile"}},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			server := providerserver.NewProtocol6(upstream.NewProvider())()
			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatalf("GetProviderSchema(): %v", err)
			}
			configType := schemas.Provider.ValueType()

			cfg, err := buildConfiguration(tc.args.creds, tc.args.settings)
			if err != nil {
				t.Fatalf("buildConfiguration(): %v", err)
			}

			got := want{}
			for key := range cfg {
				if _, ok := configType.(tftypes.Object).AttributeTypes[key]; !ok {
					got.unknownKeys = append(got.unknownKeys, key)
				}
			}

			encoded, err := json.Marshal(cfg)
			if err != nil {
				t.Fatalf("cannot encode the configuration: %v", err)
			}
			value, err := tftypes.ValueFromJSONWithOpts(encoded, configType, tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true})
			if err != nil {
				t.Fatalf("cannot build the configuration value: %v", err)
			}
			dynamic, err := tfprotov6.NewDynamicValue(configType, value)
			if err != nil {
				t.Fatalf("cannot encode the configuration value: %v", err)
			}
			resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{TerraformVersion: "crossTF000", Config: &dynamic})
			if err != nil {
				t.Fatalf("ConfigureProvider(): %v", err)
			}
			for _, d := range resp.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					got.errors = append(got.errors, d.Summary)
				}
			}

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("configuring the upstream provider (-want +got):\n%s", diff)
			}
		})
	}
}
