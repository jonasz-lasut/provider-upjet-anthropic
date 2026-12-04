// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package v1beta1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/crossplane/upjet/v2/apis/configuration/v1alpha1"
)

// AnthropicSettings are the arguments of the Anthropic provider configuration
// that are not credentials.
type AnthropicSettings struct {
	// OrganizationID is the UUID of the Anthropic organization to manage, as
	// shown in the Claude Console settings. The provider stops if the
	// credentials belong to another organization. Set it to "unchecked" to skip
	// the check, which cannot be combined with workspaceID.
	// +kubebuilder:validation:MinLength=1
	OrganizationID string `json:"organizationID"`

	// WorkspaceID is the wrkspc_... ID of the workspace to manage. The provider
	// stops if the credentials are for another workspace. Omit it for an
	// organization-level credential, such as an Admin API key.
	// +optional
	WorkspaceID *string `json:"workspaceID,omitempty"`

	// BaseURL overrides the base URL of the Anthropic API. It cannot be
	// combined with profile.
	// +optional
	BaseURL *string `json:"baseURL,omitempty"`

	// Profile is the name of a workload identity federation profile in the
	// Anthropic config directory of the provider pod (ANTHROPIC_CONFIG_DIR).
	// It replaces the credentials: set credentials.source to None.
	// +optional
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9_.-]+$`
	Profile *string `json:"profile,omitempty"`

	// Betas are sent in the anthropic-beta header for every resource that has
	// a betas field, in addition to the values of that field.
	// +optional
	// +listType=set
	Betas []string `json:"betas,omitempty"`
}

// A ProviderConfigSpec defines the desired state of a cluster-scoped
// ClusterProviderConfig. Its credential secret references carry an explicit
// namespace, because a cluster-scoped config can reference secrets in any
// namespace. The namespaced ProviderConfig uses NamespacedProviderConfigSpec
// instead, which omits the namespace.
// +kubebuilder:validation:XValidation:rule="!(has(self.profile) && has(self.baseURL))",message="baseURL cannot be combined with profile"
// +kubebuilder:validation:XValidation:rule="!(has(self.workspaceID) && self.organizationID == 'unchecked')",message="workspaceID needs the organization check: set organizationID to the organization UUID"
// +kubebuilder:validation:XValidation:rule="has(self.profile) == (self.credentials.source == 'None')",message="set credentials.source to None when, and only when, profile is set"
type ProviderConfigSpec struct {
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.exponentialFailureRateLimiter) || !has(self.exponentialFailureRateLimiter.baseDelay) || has(self.exponentialFailureRateLimiter.maxDelay) || duration(self.exponentialFailureRateLimiter.baseDelay) <= duration('60s')",message="when maxDelay is omitted it defaults to 60s; baseDelay must be <= 60s"
	ReconciliationPolicy *v1alpha1.ReconciliationPolicy `json:"reconciliationPolicy,omitempty"`

	// Credentials required to authenticate to this provider.
	Credentials ProviderCredentials `json:"credentials"`

	AnthropicSettings `json:",inline"`
}

// ProviderCredentials required to authenticate. The secret reference carries an
// explicit namespace, as used by the cluster-scoped ClusterProviderConfig.
type ProviderCredentials struct {
	// Source of the provider credentials.
	// +kubebuilder:validation:Enum=None;Secret;InjectedIdentity;Environment;Filesystem
	Source xpv2.CredentialsSource `json:"source"`

	xpv2.CommonCredentialSelectors `json:",inline"`
}

// A NamespacedProviderConfigSpec defines the desired state of a namespaced
// ProviderConfig. It mirrors ProviderConfigSpec but its credential secret
// references omit the namespace: they implicitly resolve to the namespace of
// the referencing managed resource.
// +kubebuilder:validation:XValidation:rule="!(has(self.profile) && has(self.baseURL))",message="baseURL cannot be combined with profile"
// +kubebuilder:validation:XValidation:rule="!(has(self.workspaceID) && self.organizationID == 'unchecked')",message="workspaceID needs the organization check: set organizationID to the organization UUID"
// +kubebuilder:validation:XValidation:rule="has(self.profile) == (self.credentials.source == 'None')",message="set credentials.source to None when, and only when, profile is set"
type NamespacedProviderConfigSpec struct {
	// +optional
	// +kubebuilder:validation:XValidation:rule="!has(self.exponentialFailureRateLimiter) || !has(self.exponentialFailureRateLimiter.baseDelay) || has(self.exponentialFailureRateLimiter.maxDelay) || duration(self.exponentialFailureRateLimiter.baseDelay) <= duration('60s')",message="when maxDelay is omitted it defaults to 60s; baseDelay must be <= 60s"
	ReconciliationPolicy *v1alpha1.ReconciliationPolicy `json:"reconciliationPolicy,omitempty"`

	// Credentials required to authenticate to this provider.
	Credentials NamespacedProviderCredentials `json:"credentials"`

	AnthropicSettings `json:",inline"`
}

// NamespacedProviderCredentials required to authenticate. The secret reference
// omits the namespace and resolves to the namespace of the referencing managed
// resource. It mirrors xpv2.CommonCredentialSelectors but uses a
// LocalSecretKeySelector for the secret reference.
type NamespacedProviderCredentials struct {
	// Source of the provider credentials.
	// +kubebuilder:validation:Enum=None;Secret;InjectedIdentity;Environment;Filesystem
	Source xpv2.CredentialsSource `json:"source"`

	// Fs is a reference to a filesystem location that contains credentials that
	// must be used to connect to the provider.
	// +optional
	Fs *xpv2.FsSelector `json:"fs,omitempty"`

	// Env is a reference to an environment variable that contains credentials
	// that must be used to connect to the provider.
	// +optional
	Env *xpv2.EnvSelector `json:"env,omitempty"`

	// A SecretRef is a reference to a secret key in the same namespace as the
	// referencing managed resource that contains the credentials that must be
	// used to connect to the provider.
	// +optional
	SecretRef *xpv2.LocalSecretKeySelector `json:"secretRef,omitempty"`
}

// A ProviderConfigStatus reflects the observed state of a ProviderConfig.
type ProviderConfigStatus struct {
	xpv2.ProviderConfigStatus `json:",inline"`
}

// +kubebuilder:object:root=true

// A ProviderConfig configures a Anthropic provider.
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="SECRET-NAME",type="string",JSONPath=".spec.credentials.secretRef.name",priority=1
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,anthropic}
type ProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   NamespacedProviderConfigSpec `json:"spec"`
	Status ProviderConfigStatus         `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ProviderConfigList contains a list of ProviderConfig.
type ProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfig `json:"items"`
}

// +kubebuilder:object:root=true

// A ProviderConfigUsage indicates that a resource is using a ProviderConfig.
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="CONFIG-NAME",type="string",JSONPath=".providerConfigRef.name"
// +kubebuilder:printcolumn:name="RESOURCE-KIND",type="string",JSONPath=".resourceRef.kind"
// +kubebuilder:printcolumn:name="RESOURCE-NAME",type="string",JSONPath=".resourceRef.name"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,provider,anthropic}
type ProviderConfigUsage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	xpv2.TypedProviderConfigUsage `json:",inline"`
}

// +kubebuilder:object:root=true

// ProviderConfigUsageList contains a list of ProviderConfigUsage
type ProviderConfigUsageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ProviderConfigUsage `json:"items"`
}

// +kubebuilder:object:root=true

// A ClusterProviderConfig configures a Anthropic provider.
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:printcolumn:name="SECRET-NAME",type="string",JSONPath=".spec.credentials.secretRef.name",priority=1
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:resource:scope=Cluster,categories={crossplane,provider,anthropic}
type ClusterProviderConfig struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ProviderConfigSpec   `json:"spec"`
	Status ProviderConfigStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ClusterProviderConfigList contains a list of ProviderConfig.
type ClusterProviderConfigList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ClusterProviderConfig `json:"items"`
}
