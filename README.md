# Crossplane provider for Entrepot

A [Crossplane](https://www.crossplane.io) provider for
[Entrepot](https://github.com/entrepotproj/entrepot), the self-hosted package repository manager
for Kubernetes. It manages Entrepot's repositories, blob stores, roles and bindings, service
accounts and tokens, scanners, waivers and policies as Kubernetes resources, both cluster-scoped
and namespaced (Crossplane v2).

It is generated with [Upjet](https://github.com/crossplane/upjet) from the
[Terraform provider for Entrepot](https://github.com/entrepotproj/terraform-provider-entrepot),
which it runs in-process: the image has no Terraform CLI or plugin, and resources behave exactly
as they do in Terraform.

## Install

Crossplane v2 or later:

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-entrepot
spec:
  package: ghcr.io/entrepotproj/provider-entrepot:v0.6.0
```

## Configure

The provider authenticates with an Entrepot admin token (a service account bound to the `admin`
role, or the bootstrap token). Put it in a secret as JSON:

```bash
kubectl -n crossplane-system create secret generic entrepot-creds \
  --from-literal=credentials='{"url": "https://entrepot.example.com", "token": "'"$ENTREPOT_TOKEN"'"}'
```

| Key | Meaning |
|---|---|
| `url` | Entrepot's URL (required) |
| `token` | API token (required) |
| `ca_cert_pem` | PEM bundle to trust, for a private CA |
| `insecure_skip_verify` | `true` to skip TLS verification (testing only) |
| `timeout_seconds` | API request timeout |

Then a `ProviderConfig` for cluster-scoped resources:

```yaml
apiVersion: entrepotproj.io/v1beta1
kind: ProviderConfig
metadata:
  name: default
spec:
  credentials:
    source: Secret
    secretRef: {name: entrepot-creds, namespace: crossplane-system, key: credentials}
```

Namespaced resources use a `ClusterProviderConfig` or a namespaced `ProviderConfig` from
`m.entrepotproj.io` (see [examples/namespaced/providerconfig](examples/namespaced/providerconfig)).

## Resources

| Kind | API group (cluster / namespaced) | Terraform resource |
|---|---|---|
| `BlobStore` | `storage.entrepotproj.io` / `storage.m.entrepotproj.io` | `entrepot_blob_store` |
| `Repository` | `repository.entrepotproj.io` / `repository.m.entrepotproj.io` | `entrepot_repository` |
| `SigningKey` | `repository.entrepotproj.io` / `repository.m.entrepotproj.io` | `entrepot_repository_signing_key` |
| `RoutingRule` | `repository.entrepotproj.io` / `repository.m.entrepotproj.io` | `entrepot_routing_rule` |
| `CleanupPolicy` | `repository.entrepotproj.io` / `repository.m.entrepotproj.io` | `entrepot_cleanup_policy` |
| `Role` | `iam.entrepotproj.io` / `iam.m.entrepotproj.io` | `entrepot_role` |
| `RoleBinding` | `iam.entrepotproj.io` / `iam.m.entrepotproj.io` | `entrepot_role_binding` |
| `ServiceAccount` | `iam.entrepotproj.io` / `iam.m.entrepotproj.io` | `entrepot_service_account` |
| `ServiceAccountToken` | `iam.entrepotproj.io` / `iam.m.entrepotproj.io` | `entrepot_service_account_token` |
| `GitLabTrustPolicy` | `iam.entrepotproj.io` / `iam.m.entrepotproj.io` | `entrepot_gitlab_trust_policy` |
| `Scanner` | `security.entrepotproj.io` / `security.m.entrepotproj.io` | `entrepot_scanner` |
| `Waiver` | `security.entrepotproj.io` / `security.m.entrepotproj.io` | `entrepot_waiver` |

All are `v1alpha1`. Fields are the Terraform provider's, in camelCase under `spec.forProvider`;
the [Terraform reference](https://docs.entrepotproj.io/terraform/) describes them, and
`kubectl explain repository.spec.forProvider` lists them.

- **Names.** For named objects (blob stores, repositories, roles, service accounts, scanners,
  routing rules, cleanup policies, GitLab trust policies) the Entrepot name is the
  `crossplane.io/external-name` annotation, which defaults to `metadata.name`. Role bindings,
  waivers, tokens and signing keys get their external name (the server's ID) when created.
- **References.** A repository can reference its `BlobStore` (`blobStoreRef`), group members
  (`group.membersRefs`), scanners (`scan.scannersRefs`), cleanup policies (`cleanupPoliciesRefs`)
  and routing rule (`proxy.routingRuleRef`); a signing key its repository, a role binding its
  role, and a token its service account. Each also accepts a plain name or a selector.
- **Secrets.** Write-only values (proxy passwords, S3 secret keys, scanner keys, signing keys) are
  read from Kubernetes secrets: `proxy.passwordSecretRef`, `privateKeySecretRef` and so on.
- **Tokens.** A `ServiceAccountToken`'s secret is only returned when it is created. It is written
  to the connection secret (`writeConnectionSecretToRef`) under `token`.
- **Deletion deletes content.** Deleting a `Repository` deletes its packages. On repositories you
  can't lose, leave `Delete` out of `managementPolicies` (for example
  `["Observe", "Create", "Update", "LateInitialize"]`), or set `deletionPolicy: Orphan` on
  cluster-scoped ones.

Examples: [examples/](examples) (also used by the end-to-end test) and the generated
[examples-generated/](examples-generated).

## Development

Requires Go (see `go.mod`). Code generation needs no Terraform CLI: `cmd/schema` reads the schema
from the Terraform provider in-process, and its documentation comes from the Go module.

```bash
make generate           # schema, metadata, APIs, controllers, CRDs (after changing config/ or the Terraform provider version)
make lint test          # go vet, gofmt and unit tests
make test-integration   # against a server: ENTREPOT_BINARY (+ Postgres) or ENTREPOT_URL/ENTREPOT_TOKEN
make run                # run the provider against the current kubeconfig
```

- **Configuration** is in [`config/`](config): API groups and kinds, external names, references
  and connection details.
- **Integration tests** ([`test/integration`](test/integration)) drive the generated resources
  against a real Entrepot server with an in-memory Kubernetes API.
- **The end-to-end test** ([`hack/e2e.sh`](hack/e2e.sh)) runs in CI on kind: it applies the
  examples, waits for them to be Ready, checks Entrepot, reverts a change made by hand and deletes
  everything.

To pick up a new Terraform provider release:

```bash
go get github.com/entrepotproj/terraform-provider-entrepot@vX.Y.Z
make generate
```

## Releases

Every push to `main` runs CI, then [semantic-release](https://semantic-release.gitbook.io): a
`fix:` commit makes a patch release, `feat:` a minor one and `!`/`BREAKING CHANGE:` a major one.
The release job pushes the multi-arch package to `ghcr.io/entrepotproj/provider-entrepot:<tag>`,
then copies it to the Upbound Marketplace (`xpkg.upbound.io/<UPBOUND_ORG>/provider-entrepot:<tag>`)
when the `UPBOUND_ORG` variable and the `UPBOUND_ACCESS_ID` and `UPBOUND_TOKEN` secrets (an
Upbound robot token) are set, and attaches the Marketplace listing's icon
(`extensions/icons/icon.svg`). To copy an earlier release, run the **Upbound Marketplace** workflow
by hand with its tag.

Versions started aligned with the Terraform provider: v0.4.0 is built from
terraform-provider-entrepot v0.4.0. Later releases follow this repository's own commits, so
check `go.mod` for the Terraform provider version a release contains.

## License

Apache License 2.0. See [LICENSE](LICENSE).
