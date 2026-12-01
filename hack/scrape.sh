#!/usr/bin/env bash
# Writes config/provider-metadata.yaml (resource descriptions, argument docs
# and examples) from the docs/resources pages of the Terraform provider
# version in go.mod. Run from the repository root.
set -euo pipefail
docs="$(go list -m -f '{{.Dir}}' github.com/entrepotproj/terraform-provider-entrepot)/docs/resources"
go tool scraper -n entrepotproj/entrepot -r "$docs" -o config/provider-metadata.yaml
