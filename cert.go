package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"time"
)

// certificate makes the certificate on the first start, keeps it in a Secret and tells Kubernetes to trust it.
// To renew it, delete the Secret and restart the gate.
func certificate(call func(method, path string, body any) (int, obj, error), home string) (tls.Certificate, error) {
	none, path := tls.Certificate{}, "/api/v1/namespaces/"+home+"/secrets"
	code, secret, err := call("GET", path+"/agent-gate-tls", nil)
	if err != nil {
		return none, err
	}
	if code == 404 {
		cert, key, err := newCertificate("agent-gate." + home + ".svc")
		if err != nil {
			return none, err
		}
		data := map[string]any{"tls.crt": base64.StdEncoding.EncodeToString(cert), "tls.key": base64.StdEncoding.EncodeToString(key)}
		code, secret, err = call("POST", path, map[string]any{"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/tls", "metadata": map[string]any{"name": "agent-gate-tls"}, "data": data})
		if err != nil {
			return none, err
		}
	}
	if code >= 300 {
		return none, fmt.Errorf("reading the certificate: %s", secret.text("message"))
	}
	cert, _ := base64.StdEncoding.DecodeString(secret.text("data", "tls.crt"))
	key, _ := base64.StdEncoding.DecodeString(secret.text("data", "tls.key"))
	const hooks = "/apis/admissionregistration.k8s.io/v1/validatingwebhookconfigurations/agent-gate"
	code, hook, err := call("GET", hooks, nil)
	if err != nil || code != 200 {
		return none, fmt.Errorf("reading the webhook: %d %v", code, err)
	}
	list, _ := hook["webhooks"].([]any)
	for _, w := range list {
		obj(w.(map[string]any)).section("clientConfig")["caBundle"] = secret.text("data", "tls.crt")
	}
	if code, hook, err = call("PUT", hooks, hook); err != nil || code != 200 {
		return none, fmt.Errorf("writing the webhook: %d %v %s", code, err, hook.text("message"))
	}
	return tls.X509KeyPair(cert, key)
}

func newCertificate(host string) (cert, key []byte, err error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	t := x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: host}, DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &t, &t, &private.PublicKey, private)
	if err != nil {
		return nil, nil, err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(private)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}), err
}
