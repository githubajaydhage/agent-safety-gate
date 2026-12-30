package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// obj is a Kubernetes object. A missing part reads as empty, so the rules stay short.
type obj map[string]any

func (o obj) at(path ...string) any {
	var v any = map[string]any(o)
	for _, p := range path {
		m, _ := v.(map[string]any)
		v = m[p]
	}
	return v
}
func (o obj) section(path ...string) obj { m, _ := o.at(path...).(map[string]any); return m }
func (o obj) text(path ...string) string { s, _ := o.at(path...).(string); return s }
func (o obj) truth(path ...string) bool  { b, _ := o.at(path...).(bool); return b }
func (o obj) number(path ...string) int  { f, _ := o.at(path...).(float64); return int(f) }
func (o obj) items(path ...string) []obj {
	return each(o.at(path...), func(v any) obj { m, _ := v.(map[string]any); return m })
}
func (o obj) texts(path ...string) []string {
	return each(o.at(path...), func(v any) string { s, _ := v.(string); return s })
}

func each[T any](list any, f func(any) T) (out []T) {
	l, _ := list.([]any)
	for _, v := range l {
		out = append(out, f(v))
	}
	return out
}

func (o obj) owner() string {
	for _, w := range o.items("metadata", "ownerReferences") {
		if w.truth("controller") {
			return w.text("uid")
		}
	}
	return ""
}

func (o obj) running() bool {
	for _, c := range o.items("status", "conditions") {
		if c.text("type") == "Ready" {
			return c.text("status") == "True" && o.at("metadata", "deletionTimestamp") == nil
		}
	}
	return false
}

// cluster reads from the Kubernetes API. The first error is kept, and a request that could not be checked is never waved through.
type cluster struct {
	call func(method, path string, body any) (int, obj, error)
	err  error
}

func (c *cluster) get(path string) obj {
	code, o, err := c.call("GET", path, nil)
	if err == nil && code != 200 && code != 404 {
		err = fmt.Errorf("%s answered %d", path, code)
	}
	if err != nil && c.err == nil {
		c.err = err
	}
	if code != 200 {
		return nil
	}
	return o
}

func (c *cluster) list(path string) []obj { return c.get(path).items("items") }

func (c *cluster) pods(ns string, labels obj) (out []obj) {
	for _, p := range c.list("/api/v1" + ns + "/pods") {
		match := p.running()
		for k, v := range labels {
			match = match && p.at("metadata", "labels", k) == v
		}
		if match {
			out = append(out, p)
		}
	}
	return out
}

// inside talks to the API of the cluster the gate runs in, with its own service account.
func inside() func(method, path string, body any) (int, obj, error) {
	const dir = "/var/run/secrets/kubernetes.io/serviceaccount/"
	roots := x509.NewCertPool()
	if ca, err := os.ReadFile(dir + "ca.crt"); err == nil {
		roots.AppendCertsFromPEM(ca)
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	host := "https://" + os.Getenv("KUBERNETES_SERVICE_HOST") + ":" + os.Getenv("KUBERNETES_SERVICE_PORT")
	return func(method, path string, body any) (int, obj, error) {
		data, _ := json.Marshal(body)
		req, err := http.NewRequest(method, host+path, bytes.NewReader(data))
		if err != nil {
			return 0, nil, err
		}
		token, _ := os.ReadFile(dir + "token") // it changes every hour
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		req.Header.Set("Content-Type", "application/json")
		if method == "PATCH" {
			req.Header.Set("Content-Type", "application/merge-patch+json")
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		var o obj
		json.Unmarshal(raw, &o)
		return res.StatusCode, o, err
	}
}
