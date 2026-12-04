// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestArgumentsWithEmptyObjects(t *testing.T) {
	text := func() *schema.Schema { return &schema.Schema{Type: schema.TypeString, Optional: true} }
	object := func(attributes map[string]*schema.Schema) *schema.Schema {
		return &schema.Schema{Type: schema.TypeList, MaxItems: 1, Optional: true, Elem: &schema.Resource{Schema: attributes}}
	}
	emptyObject := func() *schema.Schema { return object(map[string]*schema.Schema{}) }

	type args struct {
		arguments map[string]*schema.Schema
	}
	type want struct {
		names []string
	}
	cases := map[string]struct {
		args args
		want want
	}{
		"NoObjects": {
			args: args{arguments: map[string]*schema.Schema{
				"name":     text(),
				"metadata": {Type: schema.TypeMap, Optional: true, Elem: text()},
			}},
		},
		"ObjectWithAttributes": {
			args: args{arguments: map[string]*schema.Schema{
				"model": object(map[string]*schema.Schema{"id": text()}),
			}},
		},
		"EmptyObject": {
			args: args{arguments: map[string]*schema.Schema{
				"name":  text(),
				"scope": emptyObject(),
			}},
			want: want{names: []string{"scope"}},
		},
		"EmptyObjectBelowAnObject": {
			args: args{arguments: map[string]*schema.Schema{
				"execution_identity": object(map[string]*schema.Schema{
					"aws_role":        object(map[string]*schema.Schema{"role_arn": text()}),
					"service_account": emptyObject(),
				}),
				"model": object(map[string]*schema.Schema{"id": text()}),
			}},
			want: want{names: []string{"execution_identity"}},
		},
		"EmptyObjectInListItems": {
			args: args{arguments: map[string]*schema.Schema{
				"tools": {Type: schema.TypeList, Optional: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"name":     text(),
					"disabled": emptyObject(),
				}}},
			}},
			want: want{names: []string{"tools"}},
		},
		"SortedByName": {
			args: args{arguments: map[string]*schema.Schema{
				"workspaces": emptyObject(),
				"auth":       emptyObject(),
			}},
			want: want{names: []string{"auth", "workspaces"}},
		},
		"ObservedOnlyIsNotAnArgument": {
			args: args{arguments: map[string]*schema.Schema{
				"paused_reason": {Type: schema.TypeList, MaxItems: 1, Computed: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"manual": {Type: schema.TypeList, MaxItems: 1, Computed: true, Elem: &schema.Resource{Schema: map[string]*schema.Schema{}}},
				}}},
			}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := argumentsWithEmptyObjects(tc.args.arguments)
			if diff := cmp.Diff(tc.want.names, got); diff != "" {
				t.Errorf("argumentsWithEmptyObjects(...): -want, +got:\n%s", diff)
			}
		})
	}
}
