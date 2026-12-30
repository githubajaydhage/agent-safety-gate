// The parts, the steps and the setup that arch.mjs shows
export default {
 "lead": "Kubernetes itself asks the gate before every change an AI agent makes. The agent needs no special library, and it cannot forget to ask.",
 "parts": {
  "you": {
   "at": "2 1",
   "name": "You",
   "what": "You work on the cluster as always. Your requests never go through the gate, not even when it is down. You only see the questions that need a person."
  },
  "approvals": {
   "at": "4 1",
   "name": "Approvals",
   "what": "Every risky change gets a ticket. The number is made from who asks and what exactly should change, so a yes fits only this one change. It works once and ends after an hour.",
   "code": {
    "file": "main.go",
    "line": 106,
    "lines": 5,
    "text": "func ticket(r request) string {\n    what := map[string]any{\"spec\": r.Object[\"spec\"], \"data\": r.Object[\"data\"], \"options\": r.Operation}\n    raw, _ := json.Marshal([]any{r.UserInfo.Username, r.Resource, r.SubResource, r.Namespace, r.Name, r.OldObject.text(\"metadata\", \"name\"), what})\n    return fmt.Sprintf(\"%x\", sha256.Sum256(raw))[:8]\n}"
   },
   "try": "kubectl get approvals"
  },
  "agent": {
   "at": "1 2",
   "name": "AI agent",
   "what": "Runs in the namespace `ai-agents`. It may ask for almost anything that runs in the cluster, but not for roles or webhooks, because Kubernetes shows those changes to no gate.",
   "code": {
    "file": "deploy/agent-role.yaml",
    "line": 5,
    "lines": 4,
    "text": "metadata: { name: ai-agent }\nrules:\n  - { apiGroups: [\"\", apps, batch, autoscaling, policy, networking.k8s.io, gateway.networking.k8s.io, events.k8s.io, metrics.k8s.io], resources: [\"*\"], verbs: [\"*\"] }\n  - { apiGroups: [apiextensions.k8s.io, storage.k8s.io, scheduling.k8s.io, rbac.authorization.k8s.io, agentgate.githubajaydhage.github.io], resources: [\"*\"], verbs: …"
   },
   "try": "kubectl auth can-i --list --as=system:serviceaccount:ai-agents:helper"
  },
  "api": {
   "at": "2 2",
   "name": "Kubernetes API",
   "what": "Every change passes here. Kubernetes looks at who is asking, and sends only the requests of agents to the gate.",
   "code": {
    "file": "deploy/install.yaml",
    "line": 115,
    "lines": 3,
    "text": "matchConditions: # Kubernetes checks this itself, so requests of people never reach the gate\n  - name: only-agents\n    expression: \"'system:serviceaccounts:ai-agents' in request.userInfo.groups || 'ai-agents' in request.userInfo.groups\""
   },
   "try": "kubectl get validatingwebhookconfiguration agent-gate -o yaml"
  },
  "gate": {
   "at": "3 2",
   "name": "Gate",
   "what": "A small Go program without a single library, in an image that holds nothing else. It answers yes, asks a person, or says never.",
   "code": {
    "file": "main.go",
    "line": 44,
    "lines": 7,
    "text": "v := judge(r, c, g.home)\nif v.Level == allow && c.err != nil {\n    v = verdict{ask, \"The gate could not check what this would do: \" + c.err.Error()}\n}\nif v.Level == allow && !quiet(r) && g.busy(r) {\n    v = verdict{ask, fmt.Sprintf(\"This agent already made %d changes in five minutes. Something may be going in circles.\", g.limit)}\n}"
   },
   "try": "kubectl get pods -n agent-gate"
  },
  "rules": {
   "at": "4 2",
   "name": "Rules",
   "what": "They look at what a change would do right now, not at how it is called. Is this the last running copy? Would less than half remain?",
   "code": {
    "file": "rules.go",
    "line": 193,
    "lines": 9,
    "text": "func fewer(from, to int) string {\n    if from == 0 || to*2 >= from {\n        return \"\"\n    }\n    if to == 0 {\n        return \"It stops all \" + count(from, \"copy\", \"copies\") + \".\"\n    }\n    return fmt.Sprintf(\"It goes from %d copies to %d, less than half.\", from, to)\n}"
   }
  },
  "shop": {
   "at": "2 3",
   "name": "Your apps",
   "what": "Pods, services, databases. The gate counts what is running before it decides, so the same command can be harmless in one place and a disaster in another."
  },
  "log": {
   "at": "4 3",
   "name": "Log and patrol",
   "what": "Every decision is one line in the log and one number for Prometheus. Every five minutes, a patrol also looks for rights that would lead an agent around the gate.",
   "code": {
    "file": "main.go",
    "line": 177,
    "lines": 4,
    "text": "func (g *gate) patrol() {\n    c, holes := &cluster{call: g.call}, 0\n    for _, sa := range c.list(\"/api/v1/namespaces/ai-agents/serviceaccounts\") {\n        user := \"system:serviceaccount:ai-agents:\" + sa.text(\"metadata\", \"name\")"
   },
   "try": "kubectl logs -n agent-gate deploy/agent-gate"
  }
 },
 "links": [
  "agent api",
  "you api",
  "api gate",
  "gate rules",
  "gate approvals",
  "gate log",
  "api shop",
  "you approvals"
 ],
 "flows": [
  {
   "name": "Follow a risky change",
   "steps": [
    {
     "path": "agent api",
     "say": "The agent decides to clean up and deletes the namespace `shop`."
    },
    {
     "path": "api gate",
     "say": "Kubernetes sees that an agent is asking and sends the whole request to the gate. No answer within ten seconds counts as a no.",
     "code": {
      "file": "deploy/install.yaml",
      "line": 112,
      "lines": 2,
      "text": "failurePolicy: Fail # no gate, no changes by agents. People are not affected, see below.\ntimeoutSeconds: 10"
     }
    },
    {
     "path": "gate rules",
     "say": "The rules count what is inside: pods, volumes with data and services.",
     "code": {
      "file": "rules.go",
      "line": 72,
      "lines": 4,
      "text": "case \"namespaces\":\n    if del {\n        in := \"/namespaces/\" + name\n        return stop(ask, \"It removes everything in %s: %s.\", name, listed(count(len(c.list(\"/api/v1\"+in+\"/pods\")), \"pod\"), count(len(c.list(\"/api/v1\"+in+\"/persistent …"
     }
    },
    {
     "path": "gate approvals",
     "say": "The gate leaves a question for a person in the cluster.",
     "code": {
      "file": "main.go",
      "line": 128,
      "lines": 1,
      "text": "spec := map[string]any{\"agent\": r.UserInfo.Username, \"action\": action(r), \"reason\": why, \"asked\": now.Format(time.RFC3339), \"until\": now.Add(valid).Format(time.RFC3339)}"
     }
    },
    {
     "path": "gate api agent",
     "say": "The agent reads in plain words why it was stopped, and that it should not look for another way.",
     "code": {
      "file": "main.go",
      "line": 72,
      "lines": 1,
      "text": "return false, \"Stopped by the safety gate: \" + action(r) + \". \" + v.Reason + \" A person can allow exactly this, once: kubectl label approval \" + id + \" approved=yes …"
     }
    },
    {
     "path": "you approvals",
     "say": "You look at the question. If it is fine, you allow it.",
     "run": "kubectl get approvals\nkubectl label approval 3fa9c1d2 approved=yes"
    },
    {
     "path": "agent api gate approvals",
     "say": "The agent sends the same request again. The gate marks the approval as used and lets it through. A second try is stopped again.",
     "code": {
      "file": "main.go",
      "line": 137,
      "lines": 5,
      "text": "case fresh && a.text(\"metadata\", \"labels\", \"approved\") == \"yes\":\n    code, _, err = g.call(\"PATCH\", approvals+\"/\"+id, map[string]any{\"metadata\": version, \"spec\": map[string]any{\"used\": now.Format(time.RFC3339)}})\n    if err == nil && code == 200 {\n        return true, \"\"\n    }"
     }
    }
   ]
  },
  {
   "name": "Follow a harmless change",
   "steps": [
    {
     "path": "agent api",
     "say": "The agent restarts a program that hangs."
    },
    {
     "path": "api gate",
     "say": "The gate is asked here too. It is asked about every change."
    },
    {
     "path": "gate rules",
     "say": "Other copies keep running, so nobody would notice. Only the last running copy needs a question.",
     "code": {
      "file": "rules.go",
      "line": 156,
      "lines": 3,
      "text": "if left == 0 && pod.running() {\n    return stop(ask, \"It is the only running copy, so there is an outage until the next one is ready.\")\n}"
     }
    },
    {
     "path": "gate log",
     "say": "The decision is written down. More than ten changes in five minutes would need a person, because something may be going in circles.",
     "code": {
      "file": "main.go",
      "line": 48,
      "lines": 3,
      "text": "if v.Level == allow && !quiet(r) && g.busy(r) {\n    v = verdict{ask, fmt.Sprintf(\"This agent already made %d changes in five minutes. Something may be going in circles.\", g.limit)}\n}"
     }
    },
    {
     "path": "api shop",
     "say": "Kubernetes makes the change. Nobody was asked."
    }
   ]
  }
 ],
 "setup": [
  {
   "has": "api shop you gate approvals rules log",
   "say": "One command installs the gate. It makes its own certificate when it starts, so there is nothing to prepare.",
   "run": "kubectl apply -f https://raw.githubusercontent.com/githubajaydhage/agent-safety-gate/main/deploy/install.yaml"
  },
  {
   "has": "agent",
   "say": "Give your agent an account and the role that was made for it.",
   "run": "kubectl apply -f https://raw.githubusercontent.com/githubajaydhage/agent-safety-gate/main/deploy/agent-role.yaml\nkubectl create serviceaccount helper -n ai-agents\nkubectl create clusterrolebinding helper --clusterrole=ai-agent --serviceaccount=ai-agents:helper"
  },
  {
   "has": "agent api gate",
   "say": "Try it with an empty namespace. You should read \"Stopped by the safety gate\".",
   "run": "kubectl create namespace gate-test\nkubectl --as=system:serviceaccount:ai-agents:helper delete namespace gate-test"
  },
  {
   "has": "you approvals",
   "say": "Allow it once, with the number from the answer. Then run the delete command again, and it works.",
   "run": "kubectl get approvals\nkubectl label approval NUMBER approved=yes"
  },
  {
   "has": "log gate",
   "say": "Not sure yet? In this mode the gate stops nothing and only writes down what it would have stopped.",
   "run": "kubectl set env -n agent-gate deploy/agent-gate MODE=watch\nkubectl logs -n agent-gate deploy/agent-gate --follow"
  }
 ],
 "real": [
  "Start with `MODE=watch` for a week and read what it would have stopped.",
  "The gate sees what goes through the Kubernetes API. What an agent types inside a pod, or does in your cloud account, needs a guard of its own.",
  "One copy runs, on purpose, because it counts changes in memory. While it restarts, agents wait and people work on."
 ],
 "repo": "agent-safety-gate",
 "commit": "f494caee3da0"
};
