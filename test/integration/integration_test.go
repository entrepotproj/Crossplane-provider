// Package integration_test runs the generated managed resources against a
// real Entrepot server. Each test drives a resource's external client the
// way crossplane-runtime's managed reconciler does (external name,
// references, then Observe/Create/Update/Delete until up to date) with an
// in-memory Kubernetes client, so no cluster is needed.
package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	xpresource "github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	tjcontroller "github.com/crossplane/upjet/v2/pkg/controller"
	ujresource "github.com/crossplane/upjet/v2/pkg/resource"
	"github.com/crossplane/upjet/v2/pkg/terraform"
	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	apisCluster "github.com/entrepotproj/crossplane-provider/apis/cluster"
	iamv1alpha1 "github.com/entrepotproj/crossplane-provider/apis/cluster/iam/v1alpha1"
	repov1alpha1 "github.com/entrepotproj/crossplane-provider/apis/cluster/repository/v1alpha1"
	securityv1alpha1 "github.com/entrepotproj/crossplane-provider/apis/cluster/security/v1alpha1"
	storagev1alpha1 "github.com/entrepotproj/crossplane-provider/apis/cluster/storage/v1alpha1"
	clusterv1beta1 "github.com/entrepotproj/crossplane-provider/apis/cluster/v1beta1"
	apisNamespaced "github.com/entrepotproj/crossplane-provider/apis/namespaced"
	nsrepov1alpha1 "github.com/entrepotproj/crossplane-provider/apis/namespaced/repository/v1alpha1"
	nsv1beta1 "github.com/entrepotproj/crossplane-provider/apis/namespaced/v1beta1"
	"github.com/entrepotproj/crossplane-provider/config"
	"github.com/entrepotproj/crossplane-provider/internal/clients"
	"github.com/entrepotproj/crossplane-provider/internal/tfprovider"
)

const (
	systemNS = "crossplane-system"
	teamNS   = "team-a"
)

// env is a fake Kubernetes API holding the provider configs and their
// credentials secrets, plus the generated provider configuration.
type env struct {
	t                   *testing.T
	srv                 *server
	kube                client.Client
	cluster, namespaced *ujconfig.Provider
	setup               terraform.SetupFn
	ops                 *tjcontroller.OperationTrackerStore
	log                 logging.Logger
}

func newEnv(t *testing.T) *env {
	t.Helper()
	srv := getServer(t)
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{clientgoscheme.AddToScheme, apisCluster.AddToScheme, apisNamespaced.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	creds, _ := json.Marshal(map[string]string{"url": srv.URL, "token": srv.Token})
	secret := func(ns string) *corev1.Secret {
		return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "entrepot-creds", Namespace: ns},
			Data: map[string][]byte{"credentials": creds}}
	}
	selector := func(ns string) xpv2.CommonCredentialSelectors {
		return xpv2.CommonCredentialSelectors{SecretRef: &xpv2.SecretKeySelector{
			SecretReference: xpv2.SecretReference{Name: "entrepot-creds", Namespace: ns}, Key: "credentials"}}
	}
	clusterPC := &clusterv1beta1.ProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec: clusterv1beta1.ProviderConfigSpec{Credentials: clusterv1beta1.ProviderCredentials{
			Source: xpv2.CredentialsSourceSecret, CommonCredentialSelectors: selector(systemNS)}}}
	// A namespaced ProviderConfig reads the secret in the managed resource's
	// namespace.
	teamPC := &nsv1beta1.ProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: teamNS},
		Spec: nsv1beta1.ProviderConfigSpec{Credentials: nsv1beta1.ProviderCredentials{
			Source: xpv2.CredentialsSourceSecret, CommonCredentialSelectors: selector(teamNS)}}}
	kube := fake.NewClientBuilder().WithScheme(scheme).
		WithObjects(secret(systemNS), secret(teamNS), clusterPC, teamPC).Build()
	return &env{t: t, srv: srv, kube: kube,
		cluster: config.GetProvider(), namespaced: config.GetProviderNamespaced(),
		setup: clients.TerraformSetupBuilder(tfprovider.New()),
		ops:   tjcontroller.NewOperationStore(logging.NewNopLogger()), log: testLogger(t)}
}

func (e *env) providerFor(mg xpresource.Managed) *ujconfig.Provider {
	if mg.GetNamespace() != "" {
		return e.namespaced
	}
	return e.cluster
}

func (e *env) connect(mg xpresource.Managed) managed.ExternalClient {
	e.t.Helper()
	rc := e.resourceConfig(mg)
	ext, err := tjcontroller.NewTerraformPluginFrameworkConnector(e.kube, e.setup, rc, e.ops,
		tjcontroller.WithTerraformPluginFrameworkLogger(e.log)).Connect(context.Background(), mg)
	if err != nil {
		e.t.Fatalf("connect %s: %v", mg.GetName(), err)
	}
	return ext
}

func (e *env) resourceConfig(mg xpresource.Managed) *ujconfig.Resource {
	e.t.Helper()
	name := mg.(ujresource.Terraformed).GetTerraformResourceType()
	rc := e.providerFor(mg).Resources[name]
	if rc == nil {
		e.t.Fatalf("no configuration for %s", name)
	}
	return rc
}

// save stores mg in the fake API server, so other resources can reference
// it.
func (e *env) save(mg xpresource.Managed) {
	e.t.Helper()
	ctx := context.Background()
	cur := mg.DeepCopyObject().(client.Object)
	err := e.kube.Get(ctx, client.ObjectKeyFromObject(mg), cur)
	switch {
	case kerrors.IsNotFound(err):
		err = e.kube.Create(ctx, mg)
	case err == nil:
		mg.SetResourceVersion(cur.GetResourceVersion())
		err = e.kube.Update(ctx, mg)
	}
	if err != nil {
		e.t.Fatalf("save %s: %v", mg.GetName(), err)
	}
}

// apply reconciles mg until it exists and is up to date, and returns its
// connection details.
func (e *env) apply(mg xpresource.Managed) managed.ConnectionDetails {
	e.t.Helper()
	ctx := context.Background()
	if mg.GetUID() == "" {
		// The API server assigns UIDs; the ProviderConfigUsage is named
		// after it.
		mg.SetUID(types.UID(randName("uid")))
	}
	if meta.GetExternalName(mg) == "" && !e.resourceConfig(mg).ExternalName.DisableNameInitializer {
		meta.SetExternalName(mg, mg.GetName())
	}
	e.save(mg)
	if rr, ok := mg.(interface {
		ResolveReferences(context.Context, client.Reader) error
	}); ok {
		if err := rr.ResolveReferences(ctx, e.kube); err != nil {
			e.t.Fatalf("resolve references of %s: %v", mg.GetName(), err)
		}
	}
	conn := managed.ConnectionDetails{}
	for range 5 {
		ext := e.connect(mg)
		obs, err := ext.Observe(ctx, mg)
		if err != nil {
			e.t.Fatalf("observe %s: %v", mg.GetName(), err)
		}
		maps.Copy(conn, obs.ConnectionDetails)
		switch {
		case !obs.ResourceExists:
			cre, err := ext.Create(ctx, mg)
			if err != nil {
				e.t.Fatalf("create %s: %v", mg.GetName(), err)
			}
			maps.Copy(conn, cre.ConnectionDetails)
		case !obs.ResourceUpToDate:
			e.t.Logf("%s differs: %s", mg.GetName(), obs.Diff)
			upd, err := ext.Update(ctx, mg)
			if err != nil {
				e.t.Fatalf("update %s: %v", mg.GetName(), err)
			}
			maps.Copy(conn, upd.ConnectionDetails)
		default:
			e.save(mg)
			return conn
		}
		e.save(mg)
	}
	e.t.Fatalf("%s is not up to date after 5 reconciles", mg.GetName())
	return nil
}

// remove deletes mg and checks that it no longer exists.
func (e *env) remove(mg xpresource.Managed) {
	e.t.Helper()
	ctx := context.Background()
	if _, err := e.connect(mg).Delete(ctx, mg); err != nil {
		e.t.Fatalf("delete %s: %v", mg.GetName(), err)
	}
	obs, err := e.connect(mg).Observe(ctx, mg)
	if err != nil {
		e.t.Fatalf("observe deleted %s: %v", mg.GetName(), err)
	}
	if obs.ResourceExists {
		e.t.Fatalf("%s still exists after delete", mg.GetName())
	}
}

// get calls the Entrepot API with token and decodes the JSON answer.
func (e *env) get(token, path string, out any) int {
	e.t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, e.srv.URL+"/api/v1"+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, out); err != nil {
			e.t.Fatalf("GET %s: %v: %s", path, err, body)
		}
	}
	return resp.StatusCode
}

func clusterPCRef(mg interface{ SetProviderConfigReference(*xpv2.Reference) }) {
	mg.SetProviderConfigReference(&xpv2.Reference{Name: "default"})
}

// A blob store and a hosted repository that references it by
// blobStoreRef: created, updated in place and deleted.
func TestRepositoryWithBlobStoreReference(t *testing.T) {
	e := newEnv(t)
	if e.srv.DataDir == "" {
		t.Skip("needs the server's data directory (ENTREPOT_DATA_DIR) for a file blob store")
	}
	bs := &storagev1alpha1.BlobStore{ObjectMeta: metav1.ObjectMeta{Name: randName("bs")}}
	bs.Spec.ForProvider = storagev1alpha1.BlobStoreParameters{Type: ptr.To("file"),
		File: &storagev1alpha1.FileParameters{Path: ptr.To(e.srv.DataDir + "/" + bs.Name)}}
	clusterPCRef(bs)
	e.apply(bs)

	repo := &repov1alpha1.Repository{ObjectMeta: metav1.ObjectMeta{Name: randName("raw")}}
	repo.Spec.ForProvider = repov1alpha1.RepositoryParameters{Format: ptr.To("raw"), Kind: ptr.To("hosted"),
		Description: ptr.To("first"), BlobStoreRef: &xpv2.Reference{Name: bs.Name}}
	clusterPCRef(repo)
	e.apply(repo)

	var got struct {
		BlobStore, Description string
	}
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, &got); code != http.StatusOK || got.BlobStore != bs.Name || got.Description != "first" {
		t.Fatalf("created repository: %d %+v", code, got)
	}
	if u := ptr.Deref(repo.Status.AtProvider.URL, ""); !strings.HasSuffix(u, "/repository/"+repo.Name+"/") {
		t.Fatalf("status.atProvider.url = %q", u)
	}
	if meta.GetExternalName(repo) != repo.Name {
		t.Fatalf("external name %q", meta.GetExternalName(repo))
	}

	repo.Spec.ForProvider.Description = ptr.To("second")
	e.apply(repo)
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, &got); code != http.StatusOK || got.Description != "second" {
		t.Fatalf("updated repository: %d %+v", code, got)
	}

	e.remove(repo)
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, nil); code != http.StatusNotFound {
		t.Fatalf("repository after delete: %d", code)
	}
	e.remove(bs)
}

// A service account with a role binding (server-assigned ID) and a token
// whose secret is published as a connection detail and authenticates.
func TestServiceAccountTokenAndRoleBinding(t *testing.T) {
	e := newEnv(t)
	sa := &iamv1alpha1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: randName("ci")}}
	sa.Spec.ForProvider.Description = ptr.To("CI publisher")
	clusterPCRef(sa)
	e.apply(sa)

	role := &iamv1alpha1.Role{ObjectMeta: metav1.ObjectMeta{Name: randName("reader")}}
	role.Spec.ForProvider.Actions = []*string{ptr.To("read")}
	clusterPCRef(role)
	e.apply(role)

	rb := &iamv1alpha1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: randName("rb")}}
	rb.Spec.ForProvider = iamv1alpha1.RoleBindingParameters{RoleRef: &xpv2.Reference{Name: role.Name},
		SubjectType: ptr.To("user"), Subject: ptr.To("sa:" + sa.Name), RepositoryPattern: ptr.To("raw-*")}
	clusterPCRef(rb)
	e.apply(rb)
	id := meta.GetExternalName(rb)
	if id == "" || id == rb.Name {
		t.Fatalf("role binding external name %q, want the server-assigned ID", id)
	}
	var binding struct{ Role, Subject string }
	if code := e.get(e.srv.Token, "/role-bindings/"+id, &binding); code != http.StatusOK || binding.Role != role.Name || binding.Subject != "sa:"+sa.Name {
		t.Fatalf("role binding: %d %+v", code, binding)
	}

	tok := &iamv1alpha1.ServiceAccountToken{ObjectMeta: metav1.ObjectMeta{Name: randName("tok")}}
	tok.Spec.ForProvider = iamv1alpha1.ServiceAccountTokenParameters{Name: ptr.To("deploy"),
		ServiceAccountRef: &xpv2.Reference{Name: sa.Name}, ExpiresInDays: ptr.To(30.0)}
	clusterPCRef(tok)
	conn := e.apply(tok)
	secret := string(conn["token"])
	if secret == "" {
		t.Fatalf("connection details have no token: %v", slices.Collect(maps.Keys(conn)))
	}
	var me struct{ Kind, Name string }
	if code := e.get(secret, "/me", &me); code != http.StatusOK || me.Kind != "user" || me.Name != "sa:"+sa.Name {
		t.Fatalf("token from the connection secret: %d %+v", code, me)
	}
	// Observing again finds the token by its ID and keeps it.
	e.apply(tok)

	e.remove(tok)
	if code := e.get(secret, "/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("deleted token still authenticates: %d", code)
	}
	e.remove(rb)
	e.remove(role)
	e.remove(sa)
}

// A namespaced proxy repository: credentials from a namespaced
// ProviderConfig, the upstream password from a secret in the same
// namespace, and a remote URL the server normalises (trailing slash), which
// must not cause endless updates.
func TestNamespacedProxyRepository(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pw := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "upstream", Namespace: teamNS},
		Data: map[string][]byte{"password": []byte("s3cret")}}
	if err := e.kube.Create(ctx, pw); err != nil {
		t.Fatal(err)
	}
	repo := &nsrepov1alpha1.Repository{ObjectMeta: metav1.ObjectMeta{Name: randName("files"), Namespace: teamNS}}
	repo.Spec.ForProvider = nsrepov1alpha1.RepositoryParameters{Format: ptr.To("raw"), Kind: ptr.To("proxy"),
		BlobStore: ptr.To("default"),
		Proxy: &nsrepov1alpha1.ProxyParameters{RemoteURL: ptr.To("https://downloads.example.com/"),
			Username: ptr.To("mirror"),
			PasswordSecretRef: &xpv2.LocalSecretKeySelector{
				LocalSecretReference: xpv2.LocalSecretReference{Name: "upstream"}, Key: "password"}}}
	repo.SetProviderConfigReference(&xpv2.ProviderConfigReference{Kind: "ProviderConfig", Name: "default"})
	e.apply(repo)

	var got struct {
		Kind  string
		Proxy struct{ RemoteURL, Username string }
	}
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, &got); code != http.StatusOK ||
		got.Kind != "proxy" || got.Proxy.Username != "mirror" || got.Proxy.RemoteURL != "https://downloads.example.com" {
		t.Fatalf("namespaced proxy repository: %d %+v", code, got)
	}
	e.remove(repo)
}

// testLogger logs the provider's debug output to the test log when
// ENTREPOT_DEBUG is set.
func testLogger(t *testing.T) logging.Logger {
	if os.Getenv("ENTREPOT_DEBUG") == "" {
		return logging.NewNopLogger()
	}
	return logging.NewLogrLogger(zap.New(zap.UseDevMode(true), zap.WriteTo(testWriter{t})))
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// A ClamAV scanner (Entrepot 1.5.0; maxSignatureAgeHours 1.6.0): created,
// updated in place and deleted.
// The service isn't contacted until a repository scans with it.
func TestClamAVScanner(t *testing.T) {
	e := newEnv(t)
	sc := &securityv1alpha1.Scanner{ObjectMeta: metav1.ObjectMeta{Name: randName("clamav")}}
	sc.Spec.ForProvider = securityv1alpha1.ScannerParameters{Type: ptr.To("clamav"), RescanIntervalHours: ptr.To(24.0),
		Clamav: &securityv1alpha1.ClamavParameters{URL: ptr.To("http://clamav.example.invalid:9000"),
			Concurrency: ptr.To(4.0), MaxFileSizeMb: ptr.To(2000.0), MaxSignatureAgeHours: ptr.To(48.0)}}
	clusterPCRef(sc)
	e.apply(sc)

	var got struct {
		Type   string
		Clamav struct {
			URL                  string
			Concurrency          int
			MaxFileSizeMb        int
			MaxSignatureAgeHours int
		}
	}
	if code := e.get(e.srv.Token, "/scanners/"+sc.Name, &got); code != http.StatusOK || got.Type != "clamav" ||
		got.Clamav.URL != "http://clamav.example.invalid:9000" || got.Clamav.Concurrency != 4 || got.Clamav.MaxFileSizeMb != 2000 ||
		got.Clamav.MaxSignatureAgeHours != 48 {
		t.Fatalf("scanner: %d %+v", code, got)
	}

	sc.Spec.ForProvider.Clamav.Concurrency = ptr.To(8.0)
	sc.Spec.ForProvider.Clamav.MaxSignatureAgeHours = ptr.To(72.0)
	e.apply(sc)
	if code := e.get(e.srv.Token, "/scanners/"+sc.Name, &got); code != http.StatusOK || got.Clamav.Concurrency != 8 ||
		got.Clamav.MaxSignatureAgeHours != 72 {
		t.Fatalf("updated scanner: %d %+v", code, got)
	}

	e.remove(sc)
	if code := e.get(e.srv.Token, "/scanners/"+sc.Name, nil); code != http.StatusNotFound {
		t.Fatalf("scanner after delete: %d", code)
	}
}

// TestRepositoryBackgroundScanners resolves scan.backgroundScannersRefs to
// Scanner names, and moves the background role from one scanner to the other.
func TestRepositoryBackgroundScanners(t *testing.T) {
	e := newEnv(t)
	var scanners []*securityv1alpha1.Scanner
	for _, prefix := range []string{"fast", "slow"} {
		sc := &securityv1alpha1.Scanner{ObjectMeta: metav1.ObjectMeta{Name: randName(prefix)}}
		sc.Spec.ForProvider = securityv1alpha1.ScannerParameters{Type: ptr.To("clamav"),
			Clamav: &securityv1alpha1.ClamavParameters{URL: ptr.To("http://clamav.example.invalid:9000")}}
		clusterPCRef(sc)
		e.apply(sc)
		scanners = append(scanners, sc)
	}
	fast, slow := scanners[0], scanners[1]

	repo := &repov1alpha1.Repository{ObjectMeta: metav1.ObjectMeta{Name: randName("scanned")}}
	repo.Spec.ForProvider = repov1alpha1.RepositoryParameters{Format: ptr.To("raw"), Kind: ptr.To("hosted"),
		BlobStore: ptr.To("default"),
		Scan: &repov1alpha1.ScanParameters{Mode: ptr.To("quarantine"), BlockUntilScanned: ptr.To(true),
			HoldSeconds:            ptr.To(60.0),
			ScannersRefs:           []xpv2.Reference{{Name: fast.Name}, {Name: slow.Name}},
			BackgroundScannersRefs: []xpv2.Reference{{Name: slow.Name}}}}
	clusterPCRef(repo)
	e.apply(repo)

	var got struct {
		Scan struct {
			Scanners, BackgroundScanners []string
		}
	}
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, &got); code != http.StatusOK ||
		!slices.Equal(got.Scan.Scanners, []string{fast.Name, slow.Name}) ||
		!slices.Equal(got.Scan.BackgroundScanners, []string{slow.Name}) {
		t.Fatalf("created repository: %d %+v", code, got)
	}
	if bg := repo.Spec.ForProvider.Scan.BackgroundScanners; len(bg) != 1 || ptr.Deref(bg[0], "") != slow.Name {
		t.Fatalf("resolved backgroundScanners = %v", bg)
	}

	repo.Spec.ForProvider.Scan.BackgroundScanners = nil
	repo.Spec.ForProvider.Scan.BackgroundScannersRefs = []xpv2.Reference{{Name: fast.Name}}
	e.apply(repo)
	if code := e.get(e.srv.Token, "/repositories/"+repo.Name, &got); code != http.StatusOK ||
		!slices.Equal(got.Scan.BackgroundScanners, []string{fast.Name}) {
		t.Fatalf("updated repository: %d %+v", code, got)
	}

	e.remove(repo)
	for _, sc := range scanners {
		e.remove(sc)
	}
}
