// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package clients

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	rtfake "github.com/crossplane/crossplane-runtime/v2/pkg/resource/fake"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	namespacedv1beta1 "github.com/upbound/provider-anthropic/apis/namespaced/v1beta1"
	"github.com/upbound/provider-anthropic/internal/upstream"
)

const (
	exampleWorkspaceID = "wrkspc_example"
	exampleBaseURL     = "https://gateway.example.com"
	exampleBeta        = "example-beta-2026-01-01"
	exampleProfile     = "federation"
	exampleVault       = "anthropic_beta_vault"
	exampleVaultID     = "vlt_example"
)

func TestOfflineTerraformSetupBuilder(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := namespacedv1beta1.SchemeBuilder.AddToScheme(scheme); err != nil {
		t.Fatalf("cannot build the test scheme: %v", err)
	}
	missingSecret := namespacedv1beta1.ProviderCredentials{
		Source: xpv2.CredentialsSourceSecret,
		CommonCredentialSelectors: xpv2.CommonCredentialSelectors{
			SecretRef: &xpv2.SecretKeySelector{
				SecretReference: xpv2.SecretReference{Name: "missing-creds", Namespace: "crossplane-system"},
				Key:             credentialsKey,
			},
		},
	}

	type args struct {
		spec      namespacedv1beta1.ProviderConfigSpec
		reference string
	}
	type want struct {
		configuration map[string]any
		err           bool
	}
	cases := map[string]struct {
		args args
		want want
	}{
		"SecretAndChecksAreLeftOut": {
			args: args{
				reference: defaultProviderConfigName,
				spec: namespacedv1beta1.ProviderConfigSpec{
					Credentials: missingSecret,
					AnthropicSettings: namespacedv1beta1.AnthropicSettings{
						OrganizationID: exampleOrganizationID,
						WorkspaceID:    new(exampleWorkspaceID),
					},
				},
			},
			want: want{configuration: map[string]any{
				keyAPIKey:         offlineAPIKey,
				keyOrganizationID: organizationUnchecked,
			}},
		},
		"ProfileIsLeftOut": {
			args: args{
				reference: defaultProviderConfigName,
				spec: namespacedv1beta1.ProviderConfigSpec{
					Credentials: namespacedv1beta1.ProviderCredentials{Source: xpv2.CredentialsSourceNone},
					AnthropicSettings: namespacedv1beta1.AnthropicSettings{
						OrganizationID: exampleOrganizationID,
						Profile:        new(exampleProfile),
					},
				},
			},
			want: want{configuration: map[string]any{
				keyAPIKey:         offlineAPIKey,
				keyOrganizationID: organizationUnchecked,
			}},
		},
		"EndpointAndBetasAreKept": {
			args: args{
				reference: defaultProviderConfigName,
				spec: namespacedv1beta1.ProviderConfigSpec{
					Credentials: missingSecret,
					AnthropicSettings: namespacedv1beta1.AnthropicSettings{
						OrganizationID: exampleOrganizationID,
						BaseURL:        new(exampleBaseURL),
						Betas:          []string{exampleBeta},
					},
				},
			},
			want: want{configuration: map[string]any{
				keyAPIKey:         offlineAPIKey,
				keyOrganizationID: organizationUnchecked,
				keyBaseURL:        exampleBaseURL,
				keyBetas:          []any{exampleBeta},
			}},
		},
		"MissingProviderConfig": {
			args: args{
				reference: "missing",
				spec:      namespacedv1beta1.ProviderConfigSpec{Credentials: missingSecret},
			},
			want: want{err: true},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(&namespacedv1beta1.ClusterProviderConfig{
				ObjectMeta: metav1.ObjectMeta{Name: defaultProviderConfigName},
				Spec:       tc.args.spec,
			}).Build()
			mg := &rtfake.ModernManaged{ObjectMeta: metav1.ObjectMeta{Name: "example", Namespace: exampleNamespace, UID: "test-uid"}}
			mg.SetProviderConfigReference(&xpv2.ProviderConfigReference{Kind: namespacedv1beta1.ClusterProviderConfigKind, Name: tc.args.reference})

			setup, err := OfflineTerraformSetupBuilder(nil)(context.Background(), kube, mg)
			if (err != nil) != tc.want.err {
				t.Fatalf("OfflineTerraformSetupBuilder(...): error = %v, want error: %t", err, tc.want.err)
			}
			if diff := cmp.Diff(tc.want.configuration, map[string]any(setup.Configuration)); diff != "" {
				t.Errorf("OfflineTerraformSetupBuilder(...): -want, +got:\n%s", diff)
			}
		})
	}
}

// vaultReader is the real Anthropic provider, configured to send its requests
// to baseURL, together with a request to read a vault from the API.
func vaultReader(t *testing.T, baseURL string) (tfprotov6.ProviderServer, *tfprotov6.ReadResourceRequest) {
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
	configuration, err := buildConfiguration(credentials{APIKey: offlineAPIKey}, namespacedv1beta1.AnthropicSettings{
		OrganizationID: organizationUnchecked,
		BaseURL:        new(baseURL),
	})
	if err != nil {
		t.Fatalf("buildConfiguration(...): %v", err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.11.0",
		Config:           dynamicValue(t, schemas.Provider.ValueType(), configuration),
	})
	if err != nil {
		t.Fatalf("ConfigureProvider(): %v", err)
	}
	if detail := errorDetails(configured.Diagnostics); detail != "" {
		t.Fatalf("ConfigureProvider(): %s", detail)
	}
	return server, &tfprotov6.ReadResourceRequest{
		TypeName:     exampleVault,
		CurrentState: dynamicValue(t, schemas.ResourceSchemas[exampleVault].ValueType(), map[string]any{"id": exampleVaultID}),
	}
}

func dynamicValue(t *testing.T, typ tftypes.Type, content map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	encoded, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("cannot encode %v: %v", content, err)
	}
	value, err := tftypes.ValueFromJSONWithOpts(encoded, typ, tftypes.ValueFromJSONOpts{}) //nolint:staticcheck // the conversion upjet uses
	if err != nil {
		t.Fatalf("the upstream schema rejects %s: %v", encoded, err)
	}
	dynamic, err := tfprotov6.NewDynamicValue(typ, value)
	if err != nil {
		t.Fatalf("cannot encode a value: %v", err)
	}
	return &dynamic
}

func errorDetails(diagnostics []*tfprotov6.Diagnostic) string {
	var details []string
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			details = append(details, d.Summary+": "+d.Detail)
		}
	}
	return strings.Join(details, "\n")
}

// TestOfflineHTTPTransport reads a vault through the real Anthropic provider.
// Before EnableOfflineHTTPTransport the request reaches the API, here a local
// server. After it, a provider configured the same way sends nothing.
func TestOfflineHTTPTransport(t *testing.T) {
	var requests atomic.Int64
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"not_found_error","message":"not found"}}`))
	}))
	t.Cleanup(api.Close)
	ctx := context.Background()

	online, read := vaultReader(t, api.URL)
	if _, err := online.ReadResource(ctx, read); err != nil {
		t.Fatalf("ReadResource() online: %v", err)
	}
	reached := requests.Load()
	if reached == 0 {
		t.Fatal("ReadResource() online: the request didn't reach the API, so this test can't tell a blocked request from one that is never made")
	}

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	EnableOfflineHTTPTransport()

	offline, read := vaultReader(t, api.URL)
	response, err := offline.ReadResource(ctx, read)
	if err != nil {
		t.Fatalf("ReadResource() offline: %v", err)
	}
	if diff := cmp.Diff(reached, requests.Load()); diff != "" {
		t.Errorf("ReadResource() offline: requests that reached the API, -want +got:\n%s", diff)
	}
	// The Terraform provider wraps the lines of the error it reports.
	detail := strings.Join(strings.Fields(errorDetails(response.Diagnostics)), " ")
	if blocked := "the offline diff server blocked an outbound request"; !strings.Contains(detail, blocked) {
		t.Errorf("ReadResource() offline: want an error containing %q, got %q", blocked, detail)
	}
}
