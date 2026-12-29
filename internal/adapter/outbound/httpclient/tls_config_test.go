package httpclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func generateTestCA(t *testing.T) (caCert *x509.Certificate, caKey *ecdsa.PrivateKey, caPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Resqui Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func issueTestCert(t *testing.T, caCert *x509.Certificate, caKey *ecdsa.PrivateKey, isClient bool, serial int64) (tls.Certificate, []byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	usage := x509.ExtKeyUsageServerAuth
	if isClient {
		usage = x509.ExtKeyUsageClientAuth
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return pair, certPEM, keyPEM
}

func TestCustomCAInTLS(t *testing.T) {
	t.Parallel()
	caCert, caKey, caPEM := generateTestCA(t)
	srvCert, _, _ := issueTestCert(t, caCert, caKey, false, 2)
	cliCert, cliCertPEM, cliKeyPEM := issueTestCert(t, caCert, caKey, true, 3)
	_ = cliCert

	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM(caPEM)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("mtls-ok"))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{srvCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    caPool,
	}
	srv.StartTLS()
	defer srv.Close()

	dir := t.TempDir()
	caPath := filepath.Join(dir, "ca.pem")
	certPath := filepath.Join(dir, "client.pem")
	keyPath := filepath.Join(dir, "client.key")
	if err := os.WriteFile(caPath, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, cliCertPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, cliKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	runner := New()

	// Sem CA nem client cert: deve falhar.
	respWithout := runner.Run(context.Background(), Spec{Method: http.MethodGet, URL: srv.URL, Options: Options{TimeoutSeconds: 5}})
	if respWithout.Error == "" {
		t.Fatalf("esperava erro TLS sem CA/client cert, recebeu status %d", respWithout.Status)
	}

	// Com CA extra e mTLS via provider global: deve passar.
	runner.SetTransportProvider(func() TransportConfig {
		return TransportConfig{
			ExtraCAFile: caPath,
			ClientCerts: []ClientCertRule{
				{Host: "127.0.0.1", CertFile: certPath, KeyFile: keyPath},
			},
		}
	})
	respWith := runner.Run(context.Background(), Spec{Method: http.MethodGet, URL: srv.URL, Options: Options{TimeoutSeconds: 5}})
	if respWith.Error != "" {
		t.Fatalf("esperava sucesso mTLS, erro: %s", respWith.Error)
	}
	if respWith.Status != http.StatusOK || respWith.Body != "mtls-ok" {
		t.Fatalf("resposta inesperada: status=%d body=%q", respWith.Status, respWith.Body)
	}
}

func TestConfigurableProxyBlocksSSRF(t *testing.T) {
	t.Parallel()
	var proxyCalled bool
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyCalled = true
		_, _ = w.Write([]byte("via-proxy:" + r.URL.String()))
	}))
	defer proxySrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("api-secreta"))
	}))
	defer apiSrv.Close()

	runner := New()
	if err := runner.ProtectListener(apiSrv.Listener.Addr()); err != nil {
		t.Fatal(err)
	}
	runner.SetTransportProvider(func() TransportConfig {
		return TransportConfig{ProxyURL: proxySrv.URL}
	})

	// Destino comum passa pelo proxy.
	respOK := runner.Run(context.Background(), Spec{Method: http.MethodGet, URL: "http://example.invalid/ping", Options: Options{TimeoutSeconds: 5}})
	if respOK.Error != "" || !proxyCalled || !strings.Contains(respOK.Body, "via-proxy:") {
		t.Fatalf("esperava passagem pelo proxy: err=%q body=%q chamado=%v", respOK.Error, respOK.Body, proxyCalled)
	}

	// Destino na porta da API é bloqueado pela trava anti-SSRF mesmo com proxy explícito.
	respBlocked := runner.Run(context.Background(), Spec{Method: http.MethodGet, URL: apiSrv.URL, Options: Options{TimeoutSeconds: 5}})
	if respBlocked.Error == "" || !strings.Contains(respBlocked.Error, "API") {
		t.Fatalf("esperava bloqueio anti-SSRF pelo proxy: err=%q body=%q", respBlocked.Error, respBlocked.Body)
	}
}
