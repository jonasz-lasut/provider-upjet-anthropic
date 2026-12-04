// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	"github.com/google/go-cmp/cmp"
)

// The versions are part of the provider's behavior: a release that derives
// another number for the same value sends every secret again.
const (
	exampleToken        = "example-token"
	exampleTokenVersion = int64(3753567685212)
	rotatedToken        = "rotated-token"
	rotatedTokenVersion = int64(192881123793455)

	exampleHeader         = "Bearer example"
	exampleHeadersVersion = int64(20794047364624)
	exampleEndpoint       = "https://collector.example.com/v1/traces"
	exampleEndpointDigest = int64(199704019959048)
	otherEndpoint         = "https://other.example.com/v1/traces"
	otherEndpointDigest   = int64(213908855218127)

	exampleRepository = "https://github.com/example/repository"
)

func TestConfigureWriteOnlySecret(t *testing.T) {
	type args struct {
		secret writeOnlySecret
		config map[string]any
	}
	type want struct {
		config map[string]any
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"SecretIsVersioned": {
			reason: "A secret gets its Terraform name and the version of its value.",
			args: args{
				secret: writeOnlySecret{name: "token"},
				config: map[string]any{"token": exampleToken, "display_name": "example"},
			},
			want: want{
				config: map[string]any{"token_wo": exampleToken, "token_wo_version": exampleTokenVersion, "display_name": "example"},
			},
		},
		"AnotherValueAnotherVersion": {
			reason: "A changed value changes the version, which is what makes the Terraform provider send it.",
			args: args{
				secret: writeOnlySecret{name: "token"},
				config: map[string]any{"token": rotatedToken},
			},
			want: want{
				config: map[string]any{"token_wo": rotatedToken, "token_wo_version": rotatedTokenVersion},
			},
		},
		"NestedSecret": {
			reason: "A secret is found at its parent path.",
			args: args{
				secret: writeOnlySecret{parent: []string{"auth", "static_bearer"}, name: "token"},
				config: map[string]any{"auth": map[string]any{"static_bearer": map[string]any{"token": exampleToken}}},
			},
			want: want{
				config: map[string]any{"auth": map[string]any{"static_bearer": map[string]any{
					"token_wo": exampleToken, "token_wo_version": exampleTokenVersion,
				}}},
			},
		},
		"SecretInListItems": {
			reason: "Every item of a list on the path is configured on its own.",
			args: args{
				secret: writeOnlySecret{parent: []string{"resources", "github_repository"}, name: "authorization_token"},
				config: map[string]any{"resources": []any{
					map[string]any{"github_repository": map[string]any{"url": exampleRepository, "authorization_token": exampleToken}},
					map[string]any{"github_repository": map[string]any{"url": exampleRepository}},
					map[string]any{"file": map[string]any{"file_id": "file_example"}},
				}},
			},
			want: want{
				config: map[string]any{"resources": []any{
					map[string]any{"github_repository": map[string]any{
						"url": exampleRepository, "authorization_token_wo": exampleToken, "authorization_token_wo_version": exampleTokenVersion,
					}},
					map[string]any{"github_repository": map[string]any{"url": exampleRepository}},
					map[string]any{"file": map[string]any{"file_id": "file_example"}},
				}},
			},
		},
		"NoSecretNoVersion": {
			reason: "A secret that is not set has no version.",
			args: args{
				secret: writeOnlySecret{parent: []string{"auth", "static_bearer"}, name: "token"},
				config: map[string]any{"auth": map[string]any{"static_bearer": map[string]any{"token": nil}, "mcp_oauth": nil}},
			},
			want: want{
				config: map[string]any{"auth": map[string]any{"static_bearer": map[string]any{}, "mcp_oauth": nil}},
			},
		},
		"MapSecret": {
			reason: "A map of secrets has one version.",
			args: args{
				secret: writeOnlySecret{name: "headers"},
				config: map[string]any{"headers": map[string]any{"authorization": exampleHeader}},
			},
			want: want{
				config: map[string]any{
					"headers_wo":         map[string]any{"authorization": exampleHeader},
					"headers_wo_version": exampleHeadersVersion,
				},
			},
		},
		"InputIsPartOfTheVersion": {
			reason: "The value of an input is digested together with the secret.",
			args: args{
				secret: writeOnlySecret{name: "headers", inputs: []string{"endpoint_url"}},
				config: map[string]any{"endpoint_url": exampleEndpoint, "headers": map[string]any{"authorization": exampleHeader}},
			},
			want: want{
				config: map[string]any{
					"endpoint_url":       exampleEndpoint,
					"headers_wo":         map[string]any{"authorization": exampleHeader},
					"headers_wo_version": exampleEndpointDigest,
				},
			},
		},
		"AnotherInputAnotherVersion": {
			reason: "A changed input sends an unchanged secret again.",
			args: args{
				secret: writeOnlySecret{name: "headers", inputs: []string{"endpoint_url"}},
				config: map[string]any{"endpoint_url": otherEndpoint, "headers": map[string]any{"authorization": exampleHeader}},
			},
			want: want{
				config: map[string]any{
					"endpoint_url":       otherEndpoint,
					"headers_wo":         map[string]any{"authorization": exampleHeader},
					"headers_wo_version": otherEndpointDigest,
				},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if err := eachObjectAt(tc.args.config, tc.args.secret.parent, tc.args.secret.configure); err != nil {
				t.Fatalf("\n%s\nconfigure(...): unexpected error: %v", tc.reason, err)
			}
			if diff := cmp.Diff(tc.want.config, tc.args.config); diff != "" {
				t.Errorf("\n%s\nconfigure(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestWriteOnlyVersionConversion(t *testing.T) {
	conversion := writeOnlyVersionConversion{secrets: []writeOnlySecret{
		{parent: []string{"auth", "static_bearer"}, name: "token"},
		{parent: []string{"resources", "github_repository"}, name: "authorization_token"},
	}}
	observed := float64(exampleTokenVersion)

	type args struct {
		params map[string]any
		mode   ujconfig.Mode
	}
	type want struct {
		params map[string]any
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"StateToObservation": {
			reason: "A version in the Terraform state is observed under its plain name.",
			args: args{
				mode: ujconfig.FromTerraform,
				params: map[string]any{
					"auth":      map[string]any{"static_bearer": map[string]any{"token_wo_version": observed}},
					"resources": []any{map[string]any{"github_repository": map[string]any{"authorization_token_wo_version": observed}}},
				},
			},
			want: want{
				params: map[string]any{
					"auth":      map[string]any{"static_bearer": map[string]any{"token_version": observed}},
					"resources": []any{map[string]any{"github_repository": map[string]any{"authorization_token_version": observed}}},
				},
			},
		},
		"ObservationToState": {
			reason: "The state rebuilt from an observation has the version under its Terraform name.",
			args: args{
				mode: ujconfig.ToTerraform,
				params: map[string]any{
					"auth":      map[string]any{"static_bearer": map[string]any{"token_version": observed}},
					"resources": []any{map[string]any{"github_repository": map[string]any{"authorization_token_version": observed}}},
				},
			},
			want: want{
				params: map[string]any{
					"auth":      map[string]any{"static_bearer": map[string]any{"token_wo_version": observed}},
					"resources": []any{map[string]any{"github_repository": map[string]any{"authorization_token_wo_version": observed}}},
				},
			},
		},
		"NothingToRename": {
			reason: "Parameters without a version are left alone.",
			args: args{
				mode:   ujconfig.ToTerraform,
				params: map[string]any{"display_name": "example", "auth": map[string]any{"mcp_oauth": map[string]any{}}},
			},
			want: want{
				params: map[string]any{"display_name": "example", "auth": map[string]any{"mcp_oauth": map[string]any{}}},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := conversion.Convert(tc.args.params, nil, tc.args.mode)
			if err != nil {
				t.Fatalf("\n%s\nConvert(...): unexpected error: %v", tc.reason, err)
			}
			if diff := cmp.Diff(tc.want.params, got); diff != "" {
				t.Errorf("\n%s\nConvert(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}
