package main

import (
	"fmt"
	"slices"
	"strings"
)

// A request as Kubernetes sends it to the gate. Only the parts that matter here.
type request struct {
	UID         string
	Resource    struct{ Group, Version, Resource string }
	SubResource string
	Name        string
	Namespace   string
	Operation   string
	UserInfo    struct{ Username string }
	Object      obj
	OldObject   obj
	DryRun      bool
}

type level string

const (
	allow level = "allow" // goes through
	ask   level = "ask"   // needs a person
	never level = "never" // not even a person can allow it here
)

type verdict struct {
	Level  level  `json:"level"`
	Reason string `json:"reason"`
}

// judge looks at what a request would do to the cluster, not only at how it is called.
func judge(r request, c *cluster, home string) verdict {
	what := r.Resource.Resource
	if r.SubResource != "" {
		what += "/" + r.SubResource
	}
	name, old, obj := r.Name, r.OldObject, r.Object
	if name == "" { // "delete all" names each object only here
		name = old.text("metadata", "name")
	}
	ns, del := "/namespaces/"+r.Namespace, r.Operation == "DELETE"
	stop := func(l level, why string, args ...any) verdict { return verdict{l, fmt.Sprintf(why, args...)} }

	// The agent must not be able to free itself.
	switch {
	case r.Resource.Group == "rbac.authorization.k8s.io":
		return stop(never, "It changes who may do what, so an agent could give itself more rights.")
	case r.Resource.Group == "admissionregistration.k8s.io", r.Resource.Group == group, r.Namespace == home, what == "namespaces" && name == home:
		return stop(never, "It changes the rules that hold agents back.")
	case what == "serviceaccounts/token", r.Resource.Group == "certificates.k8s.io":
		return stop(never, "It creates another identity, which the gate would not recognise as an agent.")
	}
	was, is := podSpec(r.Resource.Resource, old), podSpec(r.Resource.Resource, obj)
	if is != nil && !del {
		if risk := hostAccess(is); risk != "" && hostAccess(was) != risk {
			return stop(never, "It starts a container with %s, which means full control of the machine.", risk)
		}
		if sa := is.text("serviceAccountName"); sa != "" && sa != "default" && sa != was.text("serviceAccountName") {
			return stop(ask, "The new pods would act as %q and no longer as the agent.", sa)
		}
	}
	if r.Namespace == "kube-system" {
		return stop(ask, "kube-system keeps the cluster itself alive.")
	}

	switch what {
	case "namespaces":
		if del {
			in := "/namespaces/" + name
			return stop(ask, "It removes everything in %s: %s.", name, listed(count(len(c.list("/api/v1"+in+"/pods")), "pod"), count(len(c.list("/api/v1"+in+"/persistentvolumeclaims")), "volume with data", "volumes with data"), count(len(c.list("/api/v1"+in+"/services")), "service")))
		}
	case "persistentvolumeclaims", "persistentvolumes":
		if del {
			return stop(ask, "The data on this volume would be gone.")
		}
	case "secrets":
		if del {
			return stop(ask, "Whatever reads this secret stops working at its next restart.")
		}
	case "customresourcedefinitions":
		if del {
			return stop(ask, "Every object of this type disappears with it.")
		}
	case "poddisruptionbudgets":
		if del {
			return stop(ask, "Without it, maintenance may stop all copies at once.")
		}
	case "nodes":
		if del {
			return stop(ask, "The pods on this machine would be thrown off.")
		}
		if obj.truth("spec", "unschedulable") && !old.truth("spec", "unschedulable") {
			closed, all := 1, c.list("/api/v1/nodes")
			for _, n := range all {
				if n.truth("spec", "unschedulable") {
					closed++
				}
			}
			if closed*3 > len(all) {
				return stop(ask, "%d of %d machines would accept no new pods.", closed, len(all))
			}
		}
	case "services":
		if del {
			if n := len(c.pods(ns, old.section("spec", "selector"))); n > 0 {
				return stop(ask, "Traffic to %s goes through this service.", count(n, "running pod"))
			}
		}
	case "networkpolicies":
		if !del && cutsOff(obj) {
			if n := len(c.pods(ns, obj.section("spec", "podSelector", "matchLabels"))); n > 0 {
				return stop(ask, "It cuts off all traffic of %s, name lookups included.", count(n, "running pod"))
			}
		}
	case "deployments", "statefulsets", "daemonsets", "replicasets":
		ready := old.number("status", "readyReplicas") + old.number("status", "numberReady")
		if del && what == "statefulsets" {
			return stop(ask, "Stateful sets run databases and queues. This one has %s ready.", count(ready, "pod"))
		}
		if del && ready > 0 {
			return stop(ask, "%s would stop.", capital(count(ready, "running pod")))
		}
		if !del && old != nil {
			if v := fewer(old.number("spec", "replicas"), obj.number("spec", "replicas")); v != "" {
				return stop(ask, "%s", v)
			}
			if v := weaker(was, is); v != "" {
				return stop(ask, "%s", v)
			}
		}
	case "deployments/scale", "statefulsets/scale", "replicasets/scale":
		if v := fewer(old.number("spec", "replicas"), obj.number("spec", "replicas")); v != "" {
			return stop(ask, "%s", v)
		}
	case "pods", "pods/eviction":
		if del || r.SubResource == "eviction" {
			pod := old
			if pod == nil {
				pod = c.get("/api/v1" + ns + "/pods/" + name)
			}
			owner := pod.owner()
			if owner == "" {
				return stop(ask, "Nothing would start this pod again.")
			}
			left := 0
			for _, p := range c.list("/api/v1" + ns + "/pods") {
				if p.owner() == owner && p.text("metadata", "name") != name && p.running() {
					left++
				}
			}
			if left == 0 && pod.running() {
				return stop(ask, "It is the only running copy, so there is an outage until the next one is ready.")
			}
		}
	case "pods/exec", "pods/attach", "pods/ephemeralcontainers":
		pod := c.get("/api/v1" + ns + "/pods/" + name)
		if sa := pod.text("spec", "serviceAccountName"); sa != "" && sa != "default" {
			return stop(ask, "Inside this pod the agent could act as %q.", sa)
		}
		for _, v := range pod.items("spec", "volumes") {
			if v.section("persistentVolumeClaim") != nil {
				return stop(ask, "This pod holds data, and the gate cannot see what is typed inside it.")
			}
		}
	}
	return verdict{allow, ""}
}

func hostAccess(spec obj) string {
	for _, k := range []string{"hostPID", "hostNetwork", "hostIPC"} {
		if spec.truth(k) {
			return k
		}
	}
	for _, v := range spec.items("volumes") {
		if v.section("hostPath") != nil {
			return "the machine's own disk"
		}
	}
	for _, c := range slices.Concat(spec.items("containers"), spec.items("initContainers")) {
		if c.truth("securityContext", "privileged") {
			return "privileged mode"
		}
	}
	return ""
}

func fewer(from, to int) string {
	if from == 0 || to*2 >= from {
		return ""
	}
	if to == 0 {
		return "It stops all " + count(from, "copy", "copies") + "."
	}
	return fmt.Sprintf("It goes from %d copies to %d, less than half.", from, to)
}

// weaker finds changes that look harmless and hurt later: another image source, or no more readiness check.
func weaker(was, is obj) string {
	before := map[string]obj{}
	for _, c := range was.items("containers") {
		before[c.text("name")] = c
	}
	for _, c := range is.items("containers") {
		b := before[c.text("name")]
		if b == nil {
			continue
		}
		if from, to := registry(b.text("image")), registry(c.text("image")); from != to {
			return fmt.Sprintf("The image would come from %s and no longer from %s.", to, from)
		}
		if b.section("readinessProbe") != nil && c.section("readinessProbe") == nil {
			return "Without the readiness check, visitors reach pods that are not ready."
		}
	}
	return ""
}

func registry(image string) string {
	first, _, more := strings.Cut(image, "/")
	if !more || !strings.ContainsAny(first, ".:") {
		return "docker.io"
	}
	return first
}

func cutsOff(policy obj) bool {
	for _, t := range policy.texts("spec", "policyTypes") {
		if len(policy.items("spec", strings.ToLower(t))) == 0 {
			return true
		}
	}
	return false
}

func podSpec(resource string, o obj) obj {
	switch resource {
	case "pods":
		return o.section("spec")
	case "deployments", "statefulsets", "daemonsets", "replicasets", "jobs", "replicationcontrollers":
		return o.section("spec", "template", "spec")
	case "cronjobs":
		return o.section("spec", "jobTemplate", "spec", "template", "spec")
	}
	return nil
}

func count(n int, one string, many ...string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, append(many, one+"s")[0])
}

func listed(parts ...string) string {
	parts = slices.DeleteFunc(parts, func(p string) bool { return strings.HasPrefix(p, "0 ") })
	if len(parts) == 0 {
		return "it is empty"
	}
	return strings.Join(parts, ", ")
}

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
