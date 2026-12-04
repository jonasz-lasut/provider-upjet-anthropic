// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/pkg/errors"
)

const (
	writeOnlySuffix = "_wo"
	versionSuffix   = "_version"

	// A version is kept in status as a JSON number, which is exact up to 53
	// bits.
	writeOnlyVersionBytes = 6

	writeOnlySecretNote         = "The API never returns the value. The provider sends it again when it changes."
	writeOnlyVersionDescription = "A number derived from the value that was last sent to the API. A value with another number is sent again."

	errFmtWriteOnlyVersion = "cannot derive the version of write-only attribute %q"
	errFmtWriteOnlyName    = "cannot expose write-only attribute %q: attribute %q exists"
)

// writeOnlyVersionInputs lists, per resource and write-only attribute, the
// attributes next to it whose values are part of its version, because the API
// discards the secret when they change.
var writeOnlyVersionInputs = map[string]map[string][]string{
	"anthropic_beta_telemetry_destination": {"headers_wo": {"endpoint_url"}},
}

// A writeOnlySecret is an attribute that the Terraform provider accepts and
// never reads back, together with the version attribute next to it. name is
// what the Crossplane API calls the secret: the Terraform name without its
// suffix.
type writeOnlySecret struct {
	parent []string
	name   string
	inputs []string
}

func (s writeOnlySecret) terraformName() string    { return s.name + writeOnlySuffix }
func (s writeOnlySecret) terraformVersion() string { return s.terraformName() + versionSuffix }
func (s writeOnlySecret) version() string          { return s.name + versionSuffix }

// WriteOnlySecrets exposes every write-only secret under its plain name and
// keeps its version out of the spec.
//
// The Terraform provider sends a write-only secret again only when its
// version attribute changes. The version is derived from the secret's value,
// so a changed Secret reaches the API and an unchanged one is never sent
// twice. The version last sent is observed in status, which keeps the
// comparison correct across a provider restart.
func WriteOnlySecrets() ujconfig.ResourceOption {
	return func(r *ujconfig.Resource) {
		secrets := exposeWriteOnlySecrets(r.TerraformResource.Schema, nil, writeOnlyVersionInputs[r.Name])
		if len(secrets) == 0 {
			return
		}
		describeByExposedNames(r, secrets)
		r.TerraformConfigurationInjector = func(_ map[string]any, tfMap map[string]any) error {
			for _, secret := range secrets {
				if err := eachObjectAt(tfMap, secret.parent, secret.configure); err != nil {
					return err
				}
			}
			return nil
		}
		r.TerraformConversions = append(r.TerraformConversions, writeOnlyVersionConversion{secrets: secrets})
	}
}

// exposeWriteOnlySecrets renames every write-only attribute that has a version
// next to it, turns the version into an observed field, and returns what it
// renamed.
func exposeWriteOnlySecrets(attributes map[string]*schema.Schema, parent []string, inputs map[string][]string) []writeOnlySecret {
	var secrets []writeOnlySecret
	for _, terraformName := range slices.Sorted(maps.Keys(attributes)) {
		attribute, ok := attributes[terraformName]
		if !ok {
			continue
		}
		path := append(slices.Clone(parent), terraformName)
		if nested, ok := attribute.Elem.(*schema.Resource); ok {
			secrets = append(secrets, exposeWriteOnlySecrets(nested.Schema, path, inputs)...)
		}
		name, isWriteOnly := strings.CutSuffix(terraformName, writeOnlySuffix)
		version, isVersioned := attributes[terraformName+versionSuffix]
		if !isWriteOnly || !isVersioned {
			continue
		}
		secret := writeOnlySecret{parent: parent, name: name, inputs: inputs[strings.Join(path, ".")]}
		for _, taken := range []string{secret.name, secret.version()} {
			if _, exists := attributes[taken]; exists {
				panic(fmt.Sprintf(errFmtWriteOnlyName, strings.Join(path, "."), taken))
			}
		}
		delete(attributes, secret.terraformName())
		delete(attributes, secret.terraformVersion())

		attribute.Description = strings.TrimSpace(withoutParagraphsAbout(attribute.Description, secret.terraformVersion()) + "\n\n" + writeOnlySecretNote)
		attributes[secret.name] = attribute

		version.Optional, version.Computed = false, true
		version.Description = writeOnlyVersionDescription
		attributes[secret.version()] = version

		secrets = append(secrets, secret)
	}
	return secrets
}

func withoutParagraphsAbout(description, term string) string {
	paragraphs := strings.Split(description, "\n\n")
	return strings.Join(slices.DeleteFunc(paragraphs, func(p string) bool { return strings.Contains(p, term) }), "\n\n")
}

// describeByExposedNames replaces the Terraform names of the secrets in the
// descriptions and the documentation examples of the resource.
func describeByExposedNames(r *ujconfig.Resource, secrets []writeOnlySecret) {
	names := make([]string, 0, 2*len(secrets))
	for _, secret := range secrets {
		names = append(names, secret.terraformName(), secret.name)
	}
	exposed := strings.NewReplacer(names...)
	redescribe(r.TerraformResource.Schema, exposed)

	if r.MetaResource == nil {
		return
	}
	for argument, doc := range r.MetaResource.ArgumentDocs {
		r.MetaResource.ArgumentDocs[argument] = exposed.Replace(doc)
	}
	for _, example := range r.MetaResource.Examples {
		for _, secret := range secrets {
			_ = eachObjectAt(example.Paved.UnstructuredContent(), secret.parent, func(object map[string]any) error {
				rename(object, secret.terraformName(), secret.name)
				delete(object, secret.terraformVersion())
				return nil
			})
		}
	}
}

func redescribe(attributes map[string]*schema.Schema, exposed *strings.Replacer) {
	for _, attribute := range attributes {
		attribute.Description = exposed.Replace(attribute.Description)
		if nested, ok := attribute.Elem.(*schema.Resource); ok {
			redescribe(nested.Schema, exposed)
		}
	}
}

// configure gives the secret in a Terraform configuration object its
// Terraform name and sets its version.
func (s writeOnlySecret) configure(object map[string]any) error {
	value := object[s.name]
	delete(object, s.name)
	if value == nil {
		return nil
	}
	version, err := s.versionOf(value, object)
	if err != nil {
		return errors.Wrapf(err, errFmtWriteOnlyVersion, s.name)
	}
	object[s.terraformName()] = value
	object[s.terraformVersion()] = version
	return nil
}

// versionOf is the leading bytes of the SHA-256 digest of the JSON encoding
// of the value and the secret's inputs. The encoding orders the keys of a map.
func (s writeOnlySecret) versionOf(value any, siblings map[string]any) (int64, error) {
	digested := make([]any, 0, 1+len(s.inputs))
	digested = append(digested, value)
	for _, input := range s.inputs {
		digested = append(digested, siblings[input])
	}
	encoded, err := json.Marshal(digested)
	if err != nil {
		return 0, err
	}
	digest := sha256.Sum256(encoded)
	return new(big.Int).SetBytes(digest[:writeOnlyVersionBytes]).Int64(), nil
}

// writeOnlyVersionConversion renames the versions between the observation and
// the Terraform state.
type writeOnlyVersionConversion struct {
	secrets []writeOnlySecret
}

func (c writeOnlyVersionConversion) Convert(params map[string]any, _ *ujconfig.Resource, mode ujconfig.Mode) (map[string]any, error) {
	for _, secret := range c.secrets {
		from, to := secret.version(), secret.terraformVersion()
		if mode == ujconfig.FromTerraform {
			from, to = to, from
		}
		_ = eachObjectAt(params, secret.parent, func(object map[string]any) error {
			rename(object, from, to)
			return nil
		})
	}
	return params, nil
}

// eachObjectAt visits every object at path below node. A list on the way is
// followed into each of its items.
func eachObjectAt(node any, path []string, visit func(map[string]any) error) error {
	switch node := node.(type) {
	case []any:
		for _, item := range node {
			if err := eachObjectAt(item, path, visit); err != nil {
				return err
			}
		}
	case map[string]any:
		if len(path) == 0 {
			return visit(node)
		}
		return eachObjectAt(node[path[0]], path[1:], visit)
	}
	return nil
}

func rename(object map[string]any, from, to string) {
	if value, ok := object[from]; ok {
		object[to] = value
		delete(object, from)
	}
}
