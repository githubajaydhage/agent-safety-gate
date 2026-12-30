# Safety gate for AI agents

**Live results: https://githubajaydhage.github.io/agent-safety-gate/**

Teams give AI agents access to Kubernetes. Sooner or later an agent deletes the wrong thing. This gate stands in between: Kubernetes asks it before every change an agent makes. Harmless changes pass, risky ones wait for a person, and a few are never allowed.

It looks at what a change would do, not at its name. Deleting one of four pods passes. Deleting the only copy of a database does not.

```
$ kubectl scale deployment checkout --replicas=0
Error: Stopped by the safety gate: change deployments/scale shop/checkout. It stops all 4 copies.
A person can allow exactly this, once: kubectl label approval fa13d46a approved=yes
```

## Install

```
kubectl apply -f https://raw.githubusercontent.com/githubajaydhage/agent-safety-gate/main/deploy/install.yaml
kubectl apply -f https://raw.githubusercontent.com/githubajaydhage/agent-safety-gate/main/deploy/agent-role.yaml
```

Run your agent in the namespace `ai-agents` and bind its service account to the role `ai-agent`. To watch first and stop nothing, set `MODE` to `watch`: the gate then only writes down what it would have stopped.

## What it decides

| | |
|---|---|
| **Passes** | Restarts, rollbacks, more copies, more memory, settings, deleting one pod of several |
| **Needs a person** | Deleting anything that holds data or serves traffic, going below half of the copies, removing a readiness check, images from another registry, blocking all traffic, `exec` into pods with data, anything in `kube-system`, more than 10 changes in 5 minutes |
| **Never** | Changing roles, webhooks or approvals, creating tokens, taking over a machine |

An approval fits exactly one change by one agent, works once and ends after an hour.

## Good to know

- **People are never affected.** Kubernetes itself sorts out requests that don't come from an agent. If the gate is down, agents wait and people work on.
- **Kubernetes shows changes to webhooks to no webhook.** An agent with that right could remove the gate. The role `ai-agent` leaves it out, and the gate checks every five minutes whether an agent has it anyway (`agent_gate_loopholes` in `/metrics`).
- **It sees changes, not reading.** What an agent may read is up to its role.
- If the gate cannot check what a change would do, the change waits for a person.

## How it is tested

`demo/run.mjs` starts a small shop with real orders on a real cluster and lets an agent try 22 dangerous changes and 13 ordinary fixes, first without the gate, then with it. The page shows the result of the last run. It runs with every change to the code and every Monday.

```
go test ./...
docker build -t ghcr.io/githubajaydhage/agent-safety-gate:1.0.0 . && docker build -t shop:demo -f demo/Dockerfile .
kind create cluster && kind load docker-image ghcr.io/githubajaydhage/agent-safety-gate:1.0.0 shop:demo
node demo/run.mjs
```

The rules are in `rules.go`. It is written in Go and uses no libraries besides Go's own.
