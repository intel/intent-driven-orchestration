package plugins

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"google.golang.org/grpc/credentials"
)

// Both registration and callbacks require certificates issued by the dedicated
// plugin CA. The remote endpoint's DNS name is verified by the gRPC client.
func pluginTLSCredentials() (credentials.TransportCredentials, error) {
	cert, err := tls.LoadX509KeyPair(os.Getenv("IDO_PLUGIN_TLS_CERT"), os.Getenv("IDO_PLUGIN_TLS_KEY"))
	if err != nil {
		return nil, fmt.Errorf("load plugin TLS key pair: %w", err)
	}
	pem, err := os.ReadFile(os.Getenv("IDO_PLUGIN_TLS_CA"))
	if err != nil {
		return nil, fmt.Errorf("load plugin TLS CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("invalid plugin TLS CA")
	}
	return credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		RootCAs:      roots, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert,
	}), nil
}
