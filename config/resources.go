package config

import (
	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
)

// groupKind is where a Terraform resource lives in the Kubernetes API.
type groupKind struct {
	group, kind string
}

// groupKinds maps each Terraform resource to its API group (under the root
// group) and kind.
var groupKinds = map[string]groupKind{
	"entrepot_blob_store": {"storage", "BlobStore"},

	"entrepot_repository":             {"repository", "Repository"},
	"entrepot_repository_signing_key": {"repository", "SigningKey"},
	"entrepot_routing_rule":           {"repository", "RoutingRule"},
	"entrepot_cleanup_policy":         {"repository", "CleanupPolicy"},

	"entrepot_role":                  {"iam", "Role"},
	"entrepot_role_binding":          {"iam", "RoleBinding"},
	"entrepot_service_account":       {"iam", "ServiceAccount"},
	"entrepot_service_account_token": {"iam", "ServiceAccountToken"},
	"entrepot_gitlab_trust_policy":   {"iam", "GitLabTrustPolicy"},

	"entrepot_scanner": {"security", "Scanner"},
	"entrepot_waiver":  {"security", "Waiver"},
}

// references maps Terraform resources to the fields that name another
// Entrepot object, and the Terraform resource each one refers to. The
// referenced object's external name is its Entrepot name.
var references = map[string]map[string]string{
	"entrepot_repository": {
		"blob_store":               "entrepot_blob_store",
		"cleanup_policies":         "entrepot_cleanup_policy",
		"group.members":            "entrepot_repository",
		"proxy.routing_rule":       "entrepot_routing_rule",
		"scan.scanners":            "entrepot_scanner",
		"scan.background_scanners": "entrepot_scanner",
	},
	"entrepot_repository_signing_key": {"repository": "entrepot_repository"},
	"entrepot_role_binding":           {"role": "entrepot_role"},
	"entrepot_service_account_token":  {"service_account": "entrepot_service_account"},
}

func configure(p *ujconfig.Provider) {
	for name, gk := range groupKinds {
		refs := references[name]
		p.AddResourceConfigurator(name, func(r *ujconfig.Resource) {
			r.ShortGroup = gk.group
			r.Kind = gk.kind
			for field, target := range refs {
				r.References[field] = ujconfig.Reference{TerraformName: target}
			}
		})
	}

	// A token's secret is only returned when it is created. It is written to
	// the connection secret as "token" (and attribute.secret).
	p.AddResourceConfigurator("entrepot_service_account_token", func(r *ujconfig.Resource) {
		r.Sensitive.AdditionalConnectionDetailsFn = func(attr map[string]any) (map[string][]byte, error) {
			conn := map[string][]byte{}
			if v, ok := attr["secret"].(string); ok && v != "" {
				conn["token"] = []byte(v)
			}
			return conn, nil
		}
	})
}
