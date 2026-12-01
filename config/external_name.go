package config

import (
	"github.com/crossplane/upjet/v2/pkg/config"
)

// placeholderID is the identifier used to look up a resource with a
// server-assigned ID before it exists. Entrepot answers 404 for it.
const placeholderID = "crossplane-placeholder"

// ExternalNameConfigs holds the external-name configuration of every
// Terraform resource the provider supports.
//
// Resources identified by their name use the Crossplane convention: the
// external name (the crossplane.io/external-name annotation, by default
// metadata.name) is the Entrepot name, so the name field is not part of the
// spec. Resources whose ID Entrepot assigns record that ID as their external
// name once created.
var ExternalNameConfigs = map[string]config.ExternalName{
	"entrepot_blob_store":          nameAsIdentifier(),
	"entrepot_cleanup_policy":      nameAsIdentifier(),
	"entrepot_gitlab_trust_policy": nameAsIdentifier(),
	"entrepot_repository":          nameAsIdentifier(),
	"entrepot_role":                nameAsIdentifier(),
	"entrepot_routing_rule":        nameAsIdentifier(),
	"entrepot_scanner":             nameAsIdentifier(),
	"entrepot_service_account":     nameAsIdentifier(),

	// The ID is the repository's name; the repository field is kept in the
	// spec so it can reference a Repository.
	"entrepot_repository_signing_key": config.FrameworkResourceWithComputedIdentifier("id", placeholderID),
	"entrepot_role_binding":           config.FrameworkResourceWithComputedIdentifier("id", placeholderID),
	"entrepot_service_account_token":  config.FrameworkResourceWithComputedIdentifier("id", placeholderID),
	"entrepot_waiver":                 config.FrameworkResourceWithComputedIdentifier("id", placeholderID),
}

// nameAsIdentifier is config.NameAsIdentifier for a Plugin Framework
// resource whose computed id attribute equals its name.
func nameAsIdentifier() config.ExternalName {
	e := config.NameAsIdentifier
	e.TFPluginFrameworkOptions.ComputedIdentifierAttributes = []string{"id"}
	return e
}

// ExternalNameConfigurations applies the external-name configuration of
// each resource.
func ExternalNameConfigurations() config.ResourceOption {
	return func(r *config.Resource) {
		if e, ok := ExternalNameConfigs[r.Name]; ok {
			r.ExternalName = e
		}
	}
}

// ExternalNameConfigured returns the resources with an external-name
// configuration, as exact-match regular expressions.
func ExternalNameConfigured() []string {
	l := make([]string, 0, len(ExternalNameConfigs))
	for name := range ExternalNameConfigs {
		l = append(l, name+"$")
	}
	return l
}
