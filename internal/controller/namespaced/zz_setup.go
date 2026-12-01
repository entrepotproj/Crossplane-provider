// SPDX-FileCopyrightText: 2024 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/crossplane/upjet/v2/pkg/controller"

	gitlabtrustpolicy "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/iam/gitlabtrustpolicy"
	role "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/iam/role"
	rolebinding "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/iam/rolebinding"
	serviceaccount "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/iam/serviceaccount"
	serviceaccounttoken "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/iam/serviceaccounttoken"
	providerconfig "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/providerconfig"
	cleanuppolicy "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/repository/cleanuppolicy"
	repository "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/repository/repository"
	routingrule "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/repository/routingrule"
	signingkey "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/repository/signingkey"
	scanner "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/security/scanner"
	waiver "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/security/waiver"
	blobstore "github.com/entrepotproj/crossplane-provider/internal/controller/namespaced/storage/blobstore"
)

// Setup creates all controllers with the supplied logger and adds them to
// the supplied manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	for _, setup := range []func(ctrl.Manager, controller.Options) error{
		gitlabtrustpolicy.Setup,
		role.Setup,
		rolebinding.Setup,
		serviceaccount.Setup,
		serviceaccounttoken.Setup,
		providerconfig.Setup,
		cleanuppolicy.Setup,
		repository.Setup,
		routingrule.Setup,
		signingkey.Setup,
		scanner.Setup,
		waiver.Setup,
		blobstore.Setup,
	} {
		if err := setup(mgr, o); err != nil {
			return err
		}
	}
	return nil
}

// SetupGated creates all controllers with the supplied logger and adds them to
// the supplied manager gated.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	for _, setup := range []func(ctrl.Manager, controller.Options) error{
		gitlabtrustpolicy.SetupGated,
		role.SetupGated,
		rolebinding.SetupGated,
		serviceaccount.SetupGated,
		serviceaccounttoken.SetupGated,
		providerconfig.SetupGated,
		cleanuppolicy.SetupGated,
		repository.SetupGated,
		routingrule.SetupGated,
		signingkey.SetupGated,
		scanner.SetupGated,
		waiver.SetupGated,
		blobstore.SetupGated,
	} {
		if err := setup(mgr, o); err != nil {
			return err
		}
	}
	return nil
}

// SetupWebhookWithManager registers conversion webhooks for all resource kinds in the group.
func SetupWebhookWithManager(mgr ctrl.Manager) error {
	for _, setup := range []func(ctrl.Manager) error{
		gitlabtrustpolicy.SetupWebhookWithManager,
		role.SetupWebhookWithManager,
		rolebinding.SetupWebhookWithManager,
		serviceaccount.SetupWebhookWithManager,
		serviceaccounttoken.SetupWebhookWithManager,
		providerconfig.SetupWebhookWithManager,
		cleanuppolicy.SetupWebhookWithManager,
		repository.SetupWebhookWithManager,
		routingrule.SetupWebhookWithManager,
		signingkey.SetupWebhookWithManager,
		scanner.SetupWebhookWithManager,
		waiver.SetupWebhookWithManager,
		blobstore.SetupWebhookWithManager,
	} {
		if err := setup(mgr); err != nil {
			return err
		}
	}
	return nil
}
