// Package config configures how Upjet generates the Crossplane provider from
// the Entrepot Terraform provider: API groups and kinds, external names,
// cross-resource references and connection details.
package config

import (
	// Embeds the provider schema and metadata.
	_ "embed"

	ujconfig "github.com/crossplane/upjet/v2/pkg/config"

	"github.com/entrepotproj/crossplane-provider/internal/tfprovider"
)

const (
	resourcePrefix = "entrepot"
	modulePath     = "github.com/entrepotproj/crossplane-provider"

	// RootGroup is the API group of the cluster-scoped resources and of the
	// ProviderConfig; resources live in <short group>.entrepotproj.io.
	RootGroup = "entrepotproj.io"
	// RootGroupNamespaced is the API group of the namespaced (Crossplane v2)
	// resources.
	RootGroupNamespaced = "m.entrepotproj.io"
)

// providerSchema is the Terraform provider's schema, written by cmd/schema.
//
//go:embed schema.json
var providerSchema string

// providerMetadata holds descriptions and examples scraped from the
// Terraform provider's documentation.
//
//go:embed provider-metadata.yaml
var providerMetadata string

// GetProvider returns the configuration of the cluster-scoped resources.
func GetProvider() *ujconfig.Provider {
	return newProvider(RootGroup)
}

// GetProviderNamespaced returns the configuration of the namespaced
// resources.
func GetProviderNamespaced() *ujconfig.Provider {
	return newProvider(RootGroupNamespaced,
		ujconfig.WithExampleManifestConfiguration(ujconfig.ExampleManifestConfiguration{
			ManagedResourceNamespace: "default",
		}))
}

func newProvider(rootGroup string, opts ...ujconfig.ProviderOption) *ujconfig.Provider {
	opts = append([]ujconfig.ProviderOption{
		ujconfig.WithRootGroup(rootGroup),
		ujconfig.WithShortName("entrepot"),
		// Every resource runs in-process through the Plugin Framework; none
		// use the Terraform CLI.
		ujconfig.WithIncludeList([]string{}),
		ujconfig.WithTerraformPluginFrameworkIncludeList(ExternalNameConfigured()),
		ujconfig.WithTerraformPluginFrameworkProvider(tfprovider.New()),
		ujconfig.WithFeaturesPackage("internal/features"),
		ujconfig.WithDefaultResourceOptions(ExternalNameConfigurations()),
	}, opts...)
	pc := ujconfig.NewProvider([]byte(providerSchema), resourcePrefix, modulePath, []byte(providerMetadata), opts...)
	configure(pc)
	pc.ConfigureResources()
	return pc
}
