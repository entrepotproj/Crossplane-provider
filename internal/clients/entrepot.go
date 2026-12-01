// Package clients configures the in-process Entrepot Terraform provider
// from the ProviderConfig of each managed resource.
package clients

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/pkg/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/upjet/v2/pkg/terraform"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"

	clusterv1beta1 "github.com/entrepotproj/crossplane-provider/apis/cluster/v1beta1"
	namespacedv1beta1 "github.com/entrepotproj/crossplane-provider/apis/namespaced/v1beta1"
)

const (
	// error messages
	errNoProviderConfig     = "no providerConfigRef provided"
	errGetProviderConfig    = "cannot get referenced ProviderConfig"
	errTrackUsage           = "cannot track ProviderConfig usage"
	errExtractCredentials   = "cannot extract credentials"
	errUnmarshalCredentials = "cannot unmarshal Entrepot credentials as JSON"
)

// Keys of the credentials JSON in the ProviderConfig's secret. They are the
// Terraform provider's settings.
const (
	keyURL                = "url"
	keyToken              = "token"
	keyCACertPEM          = "ca_cert_pem"
	keyInsecureSkipVerify = "insecure_skip_verify"
	keyTimeoutSeconds     = "timeout_seconds"
)

// TerraformSetupBuilder returns a terraform.SetupFn that configures the
// in-process Entrepot Terraform provider fwProvider with the credentials of
// the managed resource's ProviderConfig.
func TerraformSetupBuilder(fwProvider fwprovider.Provider) terraform.SetupFn {
	return func(ctx context.Context, client client.Client, mg resource.Managed) (terraform.Setup, error) {
		ps := terraform.Setup{FrameworkProvider: fwProvider}

		pcSpec, err := resolveProviderConfig(ctx, client, mg)
		if err != nil {
			return terraform.Setup{}, errors.Wrap(err, "cannot resolve provider config")
		}

		data, err := resource.CommonCredentialExtractor(ctx, pcSpec.Credentials.Source, client, pcSpec.Credentials.CommonCredentialSelectors)
		if err != nil {
			return ps, errors.Wrap(err, errExtractCredentials)
		}
		ps.Configuration, err = providerConfiguration(data)
		if err != nil {
			return ps, err
		}
		return ps, nil
	}
}

// providerConfiguration turns the credentials JSON into the Terraform
// provider's configuration. url and token are required. Booleans and numbers
// may also be given as strings ("true", "60").
func providerConfiguration(data []byte) (terraform.ProviderConfiguration, error) {
	creds := map[string]any{}
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, errors.Wrap(err, errUnmarshalCredentials)
	}
	cfg := terraform.ProviderConfiguration{}
	for _, k := range []string{keyURL, keyToken, keyCACertPEM} {
		switch v := creds[k].(type) {
		case nil:
		case string:
			if v != "" {
				cfg[k] = v
			}
		default:
			return nil, errors.Errorf("credentials: %s must be a string", k)
		}
	}
	for _, k := range []string{keyURL, keyToken} {
		if cfg[k] == nil {
			return nil, errors.Errorf("credentials: %s is required", k)
		}
	}
	switch v := creds[keyInsecureSkipVerify].(type) {
	case nil:
	case bool:
		cfg[keyInsecureSkipVerify] = v
	case string:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, errors.Errorf("credentials: %s must be true or false", keyInsecureSkipVerify)
		}
		cfg[keyInsecureSkipVerify] = b
	default:
		return nil, errors.Errorf("credentials: %s must be true or false", keyInsecureSkipVerify)
	}
	switch v := creds[keyTimeoutSeconds].(type) {
	case nil:
	case float64:
		cfg[keyTimeoutSeconds] = int64(v)
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, errors.Errorf("credentials: %s must be a number of seconds", keyTimeoutSeconds)
		}
		cfg[keyTimeoutSeconds] = n
	default:
		return nil, errors.Errorf("credentials: %s must be a number of seconds", keyTimeoutSeconds)
	}
	for k := range creds {
		switch k {
		case keyURL, keyToken, keyCACertPEM, keyInsecureSkipVerify, keyTimeoutSeconds:
		default:
			return nil, errors.Errorf("credentials: unknown key %q (expected url, token, ca_cert_pem, insecure_skip_verify, timeout_seconds)", k)
		}
	}
	return cfg, nil
}

func toSharedPCSpec(pc *clusterv1beta1.ProviderConfig) (*namespacedv1beta1.ProviderConfigSpec, error) {
	if pc == nil {
		return nil, nil
	}
	data, err := json.Marshal(pc.Spec)
	if err != nil {
		return nil, err
	}

	var mSpec namespacedv1beta1.ProviderConfigSpec
	err = json.Unmarshal(data, &mSpec)
	return &mSpec, err
}

func resolveProviderConfig(ctx context.Context, crClient client.Client, mg resource.Managed) (*namespacedv1beta1.ProviderConfigSpec, error) {
	switch managed := mg.(type) {
	case resource.LegacyManaged: //nolint:staticcheck // still handling cluster-scoped behavior
		return resolveLegacy(ctx, crClient, managed)
	case resource.ModernManaged:
		return resolveModern(ctx, crClient, managed)
	default:
		return nil, errors.New("resource is not a managed resource")
	}
}

func resolveLegacy(ctx context.Context, client client.Client, mg resource.LegacyManaged) (*namespacedv1beta1.ProviderConfigSpec, error) { //nolint:staticcheck // still handling cluster-scoped behavior
	configRef := mg.GetProviderConfigReference()
	if configRef == nil {
		return nil, errors.New(errNoProviderConfig)
	}
	pc := &clusterv1beta1.ProviderConfig{}
	if err := client.Get(ctx, types.NamespacedName{Name: configRef.Name}, pc); err != nil {
		return nil, errors.Wrap(err, errGetProviderConfig)
	}

	t := resource.NewLegacyProviderConfigUsageTracker(client, &clusterv1beta1.ProviderConfigUsage{})
	if err := t.Track(ctx, mg); err != nil {
		return nil, errors.Wrap(err, errTrackUsage)
	}

	return toSharedPCSpec(pc)
}

func resolveModern(ctx context.Context, crClient client.Client, mg resource.ModernManaged) (*namespacedv1beta1.ProviderConfigSpec, error) {
	configRef := mg.GetProviderConfigReference()
	if configRef == nil {
		return nil, errors.New(errNoProviderConfig)
	}

	pcRuntimeObj, err := crClient.Scheme().New(namespacedv1beta1.SchemeGroupVersion.WithKind(configRef.Kind))
	if err != nil {
		return nil, errors.Wrap(err, "unknown GVK for ProviderConfig")
	}
	pcObj, ok := pcRuntimeObj.(client.Object)
	if !ok {
		// This indicates a programming error, types are not properly generated
		return nil, errors.New(" is not an Object")
	}

	// Namespace will be ignored if the PC is a cluster-scoped type
	if err := crClient.Get(ctx, types.NamespacedName{Name: configRef.Name, Namespace: mg.GetNamespace()}, pcObj); err != nil {
		return nil, errors.Wrap(err, errGetProviderConfig)
	}

	var pcSpec namespacedv1beta1.ProviderConfigSpec
	pcu := &namespacedv1beta1.ProviderConfigUsage{}
	switch pc := pcObj.(type) {
	case *namespacedv1beta1.ProviderConfig:
		pcSpec = pc.Spec
		if pcSpec.Credentials.SecretRef != nil {
			pcSpec.Credentials.SecretRef.Namespace = mg.GetNamespace()
		}
	case *namespacedv1beta1.ClusterProviderConfig:
		pcSpec = pc.Spec
	default:
		return nil, errors.New("unknown provider config type")
	}
	t := resource.NewProviderConfigUsageTracker(crClient, pcu)
	if err := t.Track(ctx, mg); err != nil {
		return nil, errors.Wrap(err, errTrackUsage)
	}
	return &pcSpec, nil
}
