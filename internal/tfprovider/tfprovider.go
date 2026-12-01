// Package tfprovider returns the Entrepot Terraform provider that the
// controllers run in-process (Terraform Plugin Framework, through Upjet's
// no-fork connector), so the provider image needs no Terraform CLI or
// provider binary.
package tfprovider

import (
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"

	"github.com/entrepotproj/terraform-provider-entrepot/xpprovider"

	"github.com/entrepotproj/crossplane-provider/internal/version"
)

// UserAgent is sent with every request to the Entrepot API.
func UserAgent() string { return "crossplane-provider-entrepot/" + version.Version }

// New returns a new instance of the Entrepot Terraform provider.
func New() fwprovider.Provider { return xpprovider.New(version.Version, UserAgent()) }
