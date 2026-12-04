// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"sort"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// SkipLateInitOfEmptyObjects keeps late initialization away from every
// argument that can hold an object without attributes, such as the
// service_account of an agent's execution_identity.
//
// Late initialization can't copy such an object into the spec: it leaves its
// parent there without it. The provider then plans to unset the object on every
// reconcile, and the API puts it back on every update.
func SkipLateInitOfEmptyObjects() ujconfig.ResourceOption {
	return func(r *ujconfig.Resource) {
		r.LateInitializer.IgnoredFields = append(r.LateInitializer.IgnoredFields, argumentsWithEmptyObjects(r.TerraformResource.Schema)...)
	}
}

func argumentsWithEmptyObjects(arguments map[string]*schema.Schema) []string {
	var names []string
	for name, argument := range arguments {
		if (argument.Optional || argument.Required) && holdsEmptyObject(argument) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func holdsEmptyObject(s *schema.Schema) bool {
	object, ok := s.Elem.(*schema.Resource)
	if !ok {
		return false
	}
	if len(object.Schema) == 0 {
		return true
	}
	for _, attribute := range object.Schema {
		if holdsEmptyObject(attribute) {
			return true
		}
	}
	return false
}
