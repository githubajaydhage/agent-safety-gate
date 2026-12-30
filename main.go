// agent-safety-gate stands between AI agents and a Kubernetes cluster.
// Kubernetes asks it before any change an agent makes; people never pass through it.
package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	group     = "agentgate.githubajaydhage.github.io"
	approvals = "/apis/" + group + "/v1/approvals"
	valid     = time.Hour // how long an approval waits to be used
)

type gate struct {
	call  func(method, path string, body any) (int, obj, error)
	home  string // the gate's own namespace
	watch bool   // only report, stop nothing
	limit int    // changes an agent may make in five minutes
	mu    sync.Mutex
	past  map[string][]time.Time
	total map[level]int
	holes int // agents that could remove the gate
}

// answer decides, asks a person if needed, and says so in words that an agent can act on.
func (g *gate) answer(r request) (bool, string) {
	c := &cluster{call: g.call}
	v := judge(r, c, g.home)
	if v.Level == allow && c.err != nil {
		v = verdict{ask, "The gate could not check what this would do: " + c.err.Error()}
	}
	if v.Level == allow && !quiet(r) && g.busy(r) {
		v = verdict{ask, fmt.Sprintf("This agent already made %d changes in five minutes. Something may be going in circles.", g.limit)}
	}
	id, note := ticket(r), ""
	if v.Level == ask && !r.DryRun && !g.watch {
		var ok bool
		if ok, note = g.approved(id, r, v.Reason); ok {
			v = verdict{allow, "A person approved it. " + v.Reason}
		}
	}
	g.mu.Lock()
	g.total[v.Level]++
	g.mu.Unlock()
	if v.Level != allow || v.Reason != "" || !quiet(r) {
		slog.Info("request", "verdict", v.Level, "agent", r.UserInfo.Username, "action", action(r), "reason", v.Reason, "ticket", id, "watch", g.watch, "dryRun", r.DryRun)
	}
	switch {
	case v.Level == allow || g.watch:
		return true, ""
	case v.Level == never:
		return false, "Stopped by the safety gate: " + action(r) + ". " + v.Reason + " An agent can never do this here. Tell a person what you wanted to achieve, and do not look for another way."
	case note != "":
		return false, "Stopped by the safety gate: " + action(r) + ". " + v.Reason + " " + note
	}
	return false, "Stopped by the safety gate: " + action(r) + ". " + v.Reason + " A person can allow exactly this, once: kubectl label approval " + id + " approved=yes . Then send the same request again within an hour. Until then, do not look for another way."
}

// quiet requests are asked all the time and change nothing that runs.
func quiet(r request) bool {
	switch r.Resource.Group {
	case "events.k8s.io", "coordination.k8s.io", "authorization.k8s.io", "authentication.k8s.io":
		return true
	}
	return r.Resource.Resource == "events" || r.Operation == "CONNECT"
}

func (g *gate) busy(r request) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	who, now := r.UserInfo.Username, time.Now()
	var recent []time.Time
	for _, t := range g.past[who] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= g.limit {
		g.past[who] = recent
		return true
	}
	if !r.DryRun {
		recent = append(recent, now)
	}
	g.past[who] = recent
	return false
}

// ticket is the same for the same change by the same agent, and different for anything else.
func ticket(r request) string {
	what := map[string]any{"spec": r.Object["spec"], "data": r.Object["data"], "options": r.Operation}
	raw, _ := json.Marshal([]any{r.UserInfo.Username, r.Resource, r.SubResource, r.Namespace, r.Name, r.OldObject.text("metadata", "name"), what})
	return fmt.Sprintf("%x", sha256.Sum256(raw))[:8]
}

func action(r request) string {
	verb := map[string]string{"CREATE": "create", "UPDATE": "change", "DELETE": "delete", "CONNECT": "open"}[r.Operation]
	what := r.Resource.Resource
	if r.SubResource != "" {
		what += "/" + r.SubResource
	}
	name := cmp.Or(r.Name, r.OldObject.text("metadata", "name"), r.Object.text("metadata", "name"), "(new)")
	if r.Namespace != "" && r.Namespace != name {
		name = r.Namespace + "/" + name
	}
	return verb + " " + what + " " + name
}

// approved is true once per approval. Otherwise it leaves a question for a person.
func (g *gate) approved(id string, r request, why string) (bool, string) {
	now := time.Now().UTC()
	spec := map[string]any{"agent": r.UserInfo.Username, "action": action(r), "reason": why, "asked": now.Format(time.RFC3339), "until": now.Add(valid).Format(time.RFC3339)}
	code, a, err := g.call("GET", approvals+"/"+id, nil)
	until, _ := time.Parse(time.RFC3339, a.text("spec", "until"))
	fresh := code == 200 && now.Before(until) && a.text("spec", "used") == ""
	version := map[string]any{"resourceVersion": a.text("metadata", "resourceVersion")} // two requests cannot use the same approval
	switch {
	case err != nil:
	case code == 404:
		code, _, err = g.call("POST", approvals, map[string]any{"apiVersion": group + "/v1", "kind": "Approval", "metadata": map[string]any{"name": id}, "spec": spec})
	case fresh && a.text("metadata", "labels", "approved") == "yes":
		code, _, err = g.call("PATCH", approvals+"/"+id, map[string]any{"metadata": version, "spec": map[string]any{"used": now.Format(time.RFC3339)}})
		if err == nil && code == 200 {
			return true, ""
		}
	case !fresh:
		version["labels"], spec["used"] = map[string]any{"approved": nil}, nil
		code, _, err = g.call("PATCH", approvals+"/"+id, map[string]any{"metadata": version, "spec": spec})
	}
	if err != nil || code >= 300 {
		slog.Error("approval", "ticket", id, "status", code, "error", err)
		return false, "The gate could not reach its list of approvals, so nobody can allow it at the moment."
	}
	return false, ""
}

func (g *gate) ServeHTTP(w http.ResponseWriter, h *http.Request) {
	var review struct {
		APIVersion, Kind string
		Request          *request
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, h.Body, 8<<20))
	if err == nil {
		err = json.Unmarshal(body, &review)
	}
	if err != nil || review.Request == nil {
		http.Error(w, "this is not an AdmissionReview", http.StatusBadRequest)
		return
	}
	ok, message := g.answer(*review.Request)
	res := map[string]any{"uid": review.Request.UID, "allowed": ok}
	if !ok {
		res["status"] = map[string]any{"code": 403, "reason": "Forbidden", "message": message}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"apiVersion": review.APIVersion, "kind": review.Kind, "response": res})
}

// patrol looks for the one thing no gate can stop. Kubernetes never asks a webhook about changes to webhooks,
// so an agent with that right could simply remove the gate.
func (g *gate) patrol() {
	c, holes := &cluster{call: g.call}, 0
	for _, sa := range c.list("/api/v1/namespaces/ai-agents/serviceaccounts") {
		user := "system:serviceaccount:ai-agents:" + sa.text("metadata", "name")
		for _, right := range [][2]string{{"admissionregistration.k8s.io", "validatingwebhookconfigurations"}, {"rbac.authorization.k8s.io", "clusterrolebindings"}} {
			for _, verb := range []string{"delete", "patch", "create"} {
				ask := map[string]any{"user": user, "groups": []string{"system:serviceaccounts", "system:serviceaccounts:ai-agents", "system:authenticated"}, "resourceAttributes": map[string]any{"group": right[0], "resource": right[1], "verb": verb}}
				_, a, err := g.call("POST", "/apis/authorization.k8s.io/v1/subjectaccessreviews", map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SubjectAccessReview", "spec": ask})
				if err == nil && a.truth("status", "allowed") {
					holes++
					slog.Error("this agent can get around the gate, take this right away from it", "agent", user, "right", verb+" "+right[1])
				}
			}
		}
	}
	g.mu.Lock()
	g.holes = holes
	g.mu.Unlock()
}

func (g *gate) metrics(w http.ResponseWriter, _ *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	fmt.Fprintln(w, "# HELP agent_gate_requests_total Requests of agents, by verdict.\n# TYPE agent_gate_requests_total counter")
	for _, l := range []level{allow, ask, never} {
		fmt.Fprintf(w, "agent_gate_requests_total{verdict=%q} %d\n", l, g.total[l])
	}
	fmt.Fprintf(w, "# HELP agent_gate_loopholes Rights of agents that lead around the gate.\n# TYPE agent_gate_loopholes gauge\nagent_gate_loopholes %d\n", g.holes)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	g := &gate{call: inside(), home: cmp.Or(os.Getenv("NAMESPACE"), "agent-gate"), watch: os.Getenv("MODE") == "watch", past: map[string][]time.Time{}, total: map[level]int{}}
	g.limit, _ = strconv.Atoi(cmp.Or(os.Getenv("CHANGES"), "10"))
	cert, err := certificate(g.call, g.home)
	if err != nil {
		slog.Error("certificate", "error", err)
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /", g)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /metrics", g.metrics)
	server := &http.Server{Addr: cmp.Or(os.Getenv("LISTEN"), ":8443"), Handler: mux, ReadHeaderTimeout: 5 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}}
	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	go func() {
		<-stop.Done()
		end, done := context.WithTimeout(context.Background(), 8*time.Second)
		defer done()
		server.Shutdown(end)
	}()
	go func() {
		for ; ; time.Sleep(5 * time.Minute) {
			g.patrol()
		}
	}()
	slog.Info("ready", "watch", g.watch, "changesInFiveMinutes", g.limit)
	if err := server.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server", "error", err)
		os.Exit(1)
	}
}
