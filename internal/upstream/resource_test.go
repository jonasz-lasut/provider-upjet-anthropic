// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package upstream

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/anthropics/terraform-provider-anthropic/xpshim"
)

const (
	exampleID     = "agent_example"
	exampleName   = "example"
	nameAttribute = "name"
)

var exampleStateType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	identifierAttribute: tftypes.String,
	nameAttribute:       tftypes.String,
}}

var exampleSchema = schema.Schema{Attributes: map[string]schema.Attribute{
	identifierAttribute: schema.StringAttribute{Computed: true},
	nameAttribute:       schema.StringAttribute{Optional: true},
}}

func exampleState(id any) tftypes.Value {
	return tftypes.NewValue(exampleStateType, map[string]tftypes.Value{
		identifierAttribute: tftypes.NewValue(tftypes.String, id),
		nameAttribute:       tftypes.NewValue(tftypes.String, exampleName),
	})
}

func TestHasPlaceholderID(t *testing.T) {
	type args struct {
		state tftypes.Value
	}
	type want struct {
		placeholder bool
	}

	cases := map[string]struct {
		args args
		want want
	}{
		"Placeholder": {
			args: args{state: exampleState(PlaceholderID)},
			want: want{placeholder: true},
		},
		"IdentifierFromAPI": {
			args: args{state: exampleState(exampleID)},
		},
		"NullIdentifier": {
			args: args{state: exampleState(nil)},
		},
		"UnknownIdentifier": {
			args: args{state: exampleState(tftypes.UnknownValue)},
		},
		"NullState": {
			args: args{state: tftypes.NewValue(exampleStateType, nil)},
		},
		"NoIdentifierAttribute": {
			args: args{state: tftypes.NewValue(
				tftypes.Object{AttributeTypes: map[string]tftypes.Type{nameAttribute: tftypes.String}},
				map[string]tftypes.Value{nameAttribute: tftypes.NewValue(tftypes.String, PlaceholderID)},
			)},
		},
		"IdentifierIsNotAString": {
			args: args{state: tftypes.NewValue(
				tftypes.Object{AttributeTypes: map[string]tftypes.Type{identifierAttribute: tftypes.Number}},
				map[string]tftypes.Value{identifierAttribute: tftypes.NewValue(tftypes.Number, 1)},
			)},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := want{placeholder: hasPlaceholderID(tc.args.state)}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("hasPlaceholderID() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

type recordingResource struct {
	resource.Resource

	reads int
}

func (r *recordingResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {
	r.reads++
}

func TestGuardRead(t *testing.T) {
	type args struct {
		state tftypes.Value
	}
	type want struct {
		reads   int
		removed bool
	}

	cases := map[string]struct {
		args args
		want want
	}{
		"PlaceholderIsAnsweredWithoutRead": {
			args: args{state: exampleState(PlaceholderID)},
			want: want{reads: 0, removed: true},
		},
		"IdentifierFromAPIIsRead": {
			args: args{state: exampleState(exampleID)},
			want: want{reads: 1, removed: false},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			inner := &recordingResource{}
			guard := &placeholderGuard{Resource: inner}
			req := resource.ReadRequest{State: tfsdk.State{Raw: tc.args.state, Schema: exampleSchema}}
			resp := &resource.ReadResponse{State: tfsdk.State{Raw: tc.args.state, Schema: exampleSchema}}

			guard.Read(context.Background(), req, resp)

			got := want{reads: inner.reads, removed: resp.State.Raw.IsNull()}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(want{})); diff != "" {
				t.Errorf("Read() mismatch (-want +got):\n%s", diff)
			}
			if resp.Diagnostics.HasError() {
				t.Errorf("Read() diagnostics: %v", resp.Diagnostics)
			}
		})
	}
}

// TestGuardForwardsEveryOptionalInterface compares method sets: every exported
// method of an upstream resource must also be a method of the guard. An
// upstream release whose resources implement another optional framework
// interface, such as resource.ResourceWithIdentity, fails here until the guard
// forwards it.
func TestGuardForwardsEveryOptionalInterface(t *testing.T) {
	ctx := context.Background()
	forwarded := methodNames(reflect.TypeFor[*placeholderGuard]())

	got := map[string][]string{}
	for _, newResource := range xpshim.GetProvider().Resources(ctx) {
		r := newResource()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "anthropic"}, &metadata)
		for _, method := range methodNames(reflect.TypeOf(r)) {
			if !slices.Contains(forwarded, method) {
				got[metadata.TypeName] = append(got[metadata.TypeName], method)
			}
		}
	}

	if diff := cmp.Diff(map[string][]string{}, got); diff != "" {
		t.Errorf("methods of upstream resources the guard hides (-want +got):\n%s", diff)
	}
}

func methodNames(t reflect.Type) []string {
	names := make([]string, t.NumMethod())
	for i := range t.NumMethod() {
		names[i] = t.Method(i).Name
	}
	return names
}
