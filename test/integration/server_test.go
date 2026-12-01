package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// server is the Entrepot server the tests run against.
type server struct {
	URL, Token, DataDir string
	stop                func()
}

var current *server

// TestMain starts a throwaway Entrepot server when ENTREPOT_BINARY is set
// (with a fresh database on ENTREPOT_TEST_DATABASE_URL), or uses the one at
// ENTREPOT_URL with ENTREPOT_TOKEN. Without either, the tests skip.
func TestMain(m *testing.M) {
	code := func() int {
		s, err := start()
		if err != nil {
			fmt.Fprintln(os.Stderr, "integration:", err)
			return 1
		}
		if s != nil {
			current = s
			defer s.stop()
		}
		return m.Run()
	}()
	os.Exit(code)
}

func getServer(t *testing.T) *server {
	t.Helper()
	if current == nil {
		t.Skip("set ENTREPOT_BINARY (or ENTREPOT_URL and ENTREPOT_TOKEN) to run the integration tests")
	}
	return current
}

func randName(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func start() (*server, error) {
	if u := os.Getenv("ENTREPOT_URL"); u != "" {
		return &server{URL: strings.TrimRight(u, "/"), Token: os.Getenv("ENTREPOT_TOKEN"),
			DataDir: os.Getenv("ENTREPOT_DATA_DIR"), stop: func() {}}, nil
	}
	bin := os.Getenv("ENTREPOT_BINARY")
	if bin == "" {
		return nil, nil
	}
	admin := os.Getenv("ENTREPOT_TEST_DATABASE_URL")
	if admin == "" {
		admin = "postgres://postgres@localhost:5432/postgres?sslmode=disable"
	}
	ctx := context.Background()
	dbName := "entrepot_xp_" + strings.ReplaceAll(randName("x")[2:], "-", "")
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("connect %s: %w", admin, err)
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		_ = conn.Close(ctx)
		return nil, err
	}
	_ = conn.Close(ctx)
	dbURL, _ := url.Parse(admin)
	dbURL.Path = "/" + dbName

	dir, err := os.MkdirTemp("", "entrepot-xp-")
	if err != nil {
		return nil, err
	}
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	token := randName("xp-bootstrap")
	cfg := fmt.Sprintf(`server: {addr: "127.0.0.1:%d", baseURL: %q}
database: {url: %q}
auth:
  sessionSecret: "crossplane-test-session-secret-0123456789"
  bootstrapToken: %q
storage: {allowedRoots: [%q], tempDir: %q}
scan: {workers: 0}
cleanup: {interval: 0s}
log: {format: text, level: warn}
`, port, base, dbURL.String(), token, dataDir, dir)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return nil, err
	}
	logf, err := os.Create(filepath.Join(dir, "server.log"))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "serve", "-config", cfgPath) //nolint:gosec // test binary from the environment
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	stop := func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = logf.Close()
		if c, err := pgx.Connect(context.Background(), admin); err == nil {
			_, _ = c.Exec(context.Background(), "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
			_ = c.Close(context.Background())
		}
		if os.Getenv("ENTREPOT_KEEP") == "" {
			_ = os.RemoveAll(dir)
		} else {
			fmt.Fprintln(os.Stderr, "integration: kept", dir)
		}
	}
	if err := waitReady(base + "/readyz"); err != nil {
		stop()
		log, _ := os.ReadFile(filepath.Join(dir, "server.log"))
		return nil, fmt.Errorf("%w\n%s", err, log)
	}
	return &server{URL: base, Token: token, DataDir: dataDir, stop: stop}, nil
}

func waitReady(u string) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(u); err == nil { //nolint:noctx,gosec // local test server
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("server not ready at %s", u)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}
