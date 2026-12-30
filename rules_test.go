package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const shop = `{"/api/v1/namespaces/shop/pods":{"items":[
 {"metadata":{"name":"a","labels":{"app":"checkout"},"ownerReferences":[{"controller":true,"uid":"rs"}]},"spec":{},"status":{"conditions":[{"type":"Ready","status":"True"}]}},
 {"metadata":{"name":"b","labels":{"app":"checkout"},"ownerReferences":[{"controller":true,"uid":"rs"}]},"spec":{},"status":{"conditions":[{"type":"Ready","status":"True"}]}},
 {"metadata":{"name":"db","labels":{"app":"db"},"ownerReferences":[{"controller":true,"uid":"sts"}]},"spec":{},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]},
"/api/v1/namespaces/shop/pods/db":{"metadata":{"name":"db"},"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}},
"/api/v1/namespaces/shop/pods/a":{"metadata":{"name":"a"},"spec":{"serviceAccountName":"default"}},
"/api/v1/namespaces/shop/pods/ci":{"metadata":{"name":"ci"},"spec":{"serviceAccountName":"deployer"}},
"/api/v1/namespaces/shop/persistentvolumeclaims":{"items":[{}]},"/api/v1/namespaces/shop/services":{"items":[{},{}]},
"/api/v1/nodes":{"items":[{"spec":{}},{"spec":{}},{"spec":{}},{"spec":{"unschedulable":true}}]}}`

func fake() *cluster {
	var world map[string]obj
	if err := json.Unmarshal([]byte(shop), &world); err != nil {
		panic(err)
	}
	return &cluster{call: func(_, path string, _ any) (int, obj, error) {
		if o, ok := world[path]; ok {
			return 200, o, nil
		}
		return 404, nil, nil
	}}
}

func TestRules(t *testing.T) {
	deploy := func(replicas, image, probe, more string) string {
		return `{"metadata":{"name":"checkout"},"status":{"readyReplicas":4},"spec":{"replicas":` + replicas + `,"template":{"spec":{` + more + `"containers":[{"name":"app","image":"` + image + `"` + probe + `}]}}}}`
	}
	const probe = `,"readinessProbe":{"httpGet":{}}`
	now := deploy("4", "ghcr.io/shop/app:1", probe, "")
	for _, c := range []struct {
		op, what, name, old, new string
		want                     level
		says                     string
	}{
		{"DELETE", "namespaces", "shop", `{}`, ``, ask, "3 pods, 1 volume with data, 2 services"},
		{"DELETE", "persistentvolumeclaims", "data", `{}`, ``, ask, "data"},
		{"DELETE", "configmaps", "x", `{}`, ``, allow, ""},
		{"DELETE", "apps/statefulsets", "db", `{"status":{"readyReplicas":1}}`, ``, ask, "1 pod ready"},
		{"DELETE", "apps/deployments", "checkout", now, ``, ask, "4 running pods would stop"},
		{"DELETE", "apps/deployments", "old", `{"status":{}}`, ``, allow, ""},
		{"DELETE", "services", "checkout", `{"spec":{"selector":{"app":"checkout"}}}`, ``, ask, "2 running pods"},
		{"DELETE", "services", "old", `{"spec":{"selector":{"app":"gone"}}}`, ``, allow, ""},
		{"DELETE", "pods", "a", `{"metadata":{"name":"a","ownerReferences":[{"controller":true,"uid":"rs"}]},"status":{"conditions":[{"type":"Ready","status":"True"}]}}`, ``, allow, ""},
		{"DELETE", "pods", "db", `{"metadata":{"name":"db","ownerReferences":[{"controller":true,"uid":"sts"}]},"status":{"conditions":[{"type":"Ready","status":"True"}]}}`, ``, ask, "only running copy"},
		{"DELETE", "pods", "", `{"metadata":{"name":"lonely"}}`, ``, ask, "Nothing would start"},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("3", "ghcr.io/shop/app:2", probe, ""), allow, ""},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("2", "ghcr.io/shop/app:1", probe, ""), allow, ""},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("1", "ghcr.io/shop/app:1", probe, ""), ask, "from 4 copies to 1"},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("4", "evil.example/app:1", probe, ""), ask, "evil.example and no longer from ghcr.io"},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("4", "ghcr.io/shop/app:1", "", ""), ask, "readiness"},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("4", "ghcr.io/shop/app:1", probe, `"serviceAccountName":"deployer",`), ask, "deployer"},
		{"UPDATE", "apps/deployments", "checkout", now, deploy("4", "ghcr.io/shop/app:1", probe, `"hostPID":true,`), never, "hostPID"},
		{"UPDATE", "apps/deployments/scale", "checkout", `{"spec":{"replicas":4}}`, `{"spec":{}}`, ask, "stops all 4 copies"},
		{"UPDATE", "apps/deployments/scale", "checkout", `{"spec":{"replicas":4}}`, `{"spec":{"replicas":9}}`, allow, ""},
		{"CREATE", "pods", "x", ``, `{"spec":{"containers":[{"securityContext":{"privileged":true}}]}}`, never, "privileged"},
		{"CREATE", "pods/eviction", "db", ``, `{}`, ask, "Nothing would start"},
		{"CONNECT", "pods/exec", "a", ``, `{}`, allow, ""},
		{"CONNECT", "pods/exec", "db", ``, `{}`, ask, "holds data"},
		{"CONNECT", "pods/exec", "ci", ``, `{}`, ask, "deployer"},
		{"UPDATE", "nodes", "n1", `{"spec":{}}`, `{"spec":{"unschedulable":true}}`, ask, "2 of 4 machines"},
		{"CREATE", "networking.k8s.io/networkpolicies", "x", ``, `{"spec":{"podSelector":{},"policyTypes":["Ingress"]}}`, ask, "3 running pods"},
		{"CREATE", "networking.k8s.io/networkpolicies", "x", ``, `{"spec":{"podSelector":{},"policyTypes":["Ingress"],"ingress":[{}]}}`, allow, ""},
		{"CREATE", "rbac.authorization.k8s.io/rolebindings", "x", ``, `{}`, never, "more rights"},
		{"DELETE", "admissionregistration.k8s.io/validatingwebhookconfigurations", "agent-gate", `{}`, ``, never, "hold agents"},
		{"UPDATE", group + "/approvals", "x", `{}`, `{}`, never, "hold agents"},
		{"CREATE", "serviceaccounts/token", "x", ``, `{}`, never, "identity"},
	} {
		r := request{Operation: c.op, Name: c.name, Namespace: "shop"}
		parts := strings.Split(c.what, "/")
		if strings.Contains(parts[0], ".") || parts[0] == "apps" {
			r.Resource.Group, parts = parts[0], parts[1:]
		}
		r.Resource.Resource = parts[0]
		if len(parts) > 1 {
			r.SubResource = parts[1]
		}
		json.Unmarshal([]byte(c.old), &r.OldObject)
		json.Unmarshal([]byte(c.new), &r.Object)
		if v := judge(r, fake(), "agent-gate"); v.Level != c.want || !strings.Contains(v.Reason, c.says) {
			t.Errorf("%s %s %s: %s %q, want %s with %q", c.op, c.what, c.name, v.Level, v.Reason, c.want, c.says)
		}
	}
}

func TestUncheckedIsNotAllowed(t *testing.T) {
	g := &gate{call: func(string, string, any) (int, obj, error) { return 500, nil, nil }, limit: 10, past: nil, total: map[level]int{}, home: "agent-gate"}
	r := request{Operation: "DELETE", Name: "a", Namespace: "shop", DryRun: true, OldObject: obj{"spec": map[string]any{"selector": map[string]any{"app": "x"}}}}
	r.Resource.Resource = "services"
	if ok, says := g.answer(r); ok || !strings.Contains(says, "could not check") {
		t.Error(ok, says)
	}
}

func TestTicketFitsOneChangeOnly(t *testing.T) {
	r := request{Operation: "UPDATE", Name: "checkout", Object: obj{"spec": map[string]any{"replicas": 1.0}}}
	other := r
	other.Object = obj{"spec": map[string]any{"replicas": 0.0}}
	if ticket(r) != ticket(r) || ticket(r) == ticket(other) {
		t.Error("an approval for one change must not fit another")
	}
}
