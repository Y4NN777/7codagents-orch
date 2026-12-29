package cli

import (
	"fmt"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/host"
	"github.com/Y4NN777/7codagents-orch/internal/integration"
	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// renderHuman turns a command result into a minimal deterministic text
// rendering for human mode. Machine output is produced only by --json.
func renderHuman(result any) string {
	switch v := result.(type) {
	case string:
		if v == "" {
			return ""
		}
		return v + "\n"
	case integration.Review:
		return renderIntegrationReview(v)
	case store.Redirect:
		return renderRedirect(v)
	case mission.Mission:
		return renderMission(v)
	case mission.Event:
		return "event: " + renderEvent(v) + "\n"
	case host.Capabilities:
		return renderCapabilities(v)
	case []host.Capabilities:
		var blocks []string
		for _, caps := range v {
			blocks = append(blocks, strings.TrimSuffix(renderCapabilities(caps), "\n"))
		}
		if len(blocks) == 0 {
			return "hosts: 0\n"
		}
		return strings.Join(blocks, "\n\n") + "\n"
	case map[string]any:
		return renderMap(v)
	default:
		return fmt.Sprintf("%v\n", v)
	}
}

func renderDispatchEvent(session string, e store.DispatchEvent) string {
	mark := ""
	if e.Baseline {
		mark = "  (baseline)"
	}
	return fmt.Sprintf("%s  #%d  %s  %s%s\n", session, e.Sequence, e.State, e.Updated, mark)
}

func renderRedirect(r store.Redirect) string {
	line := fmt.Sprintf("#%d  %s  %s", r.ID, r.Run, r.State)
	if r.AdmittedRun != "" {
		line += "  " + r.AdmittedRun
	}
	return line + "  " + r.Digest + "\n"
}

func renderMap(m map[string]any) string {
	if plan, ok := m["redirect"].(store.RedirectPlan); ok {
		return fmt.Sprintf("Redirect plan  %s  %s  after #%d\nInstruction  %s\nContract  %s\nUse --json to export the grant fragment.\n", plan.Mission, plan.Run, plan.After, plan.Digest, m["contract_digest"])
	}
	if entries, ok := m["redirects"].([]store.Redirect); ok {
		var b strings.Builder
		fmt.Fprintf(&b, "Redirects  %d\n", len(entries))
		for _, r := range entries {
			b.WriteString(renderRedirect(r))
		}
		return b.String()
	}
	if id, ok := m["id"].(int64); ok && m["state"] == "withdrawn" {
		return fmt.Sprintf("#%d  %v  withdrawn\n", id, m["mission_id"])
	}
	if events, ok := m["events"].([]store.DispatchEvent); ok {
		session, _ := m["session"].(string)
		var b strings.Builder
		for _, e := range events {
			b.WriteString(renderDispatchEvent(session, e))
		}
		fmt.Fprintf(&b, "%s  %v  cursor %v\n", session, m["state"], m["cursor"])
		return b.String()
	}
	if id, ok := m["receipt_id"].(string); ok {
		return fmt.Sprintf("receipt: %s decision: %v\n", id, m["decision"])
	}
	if version, ok := m["version"].(string); ok {
		if goVersion, ok := m["go"].(string); ok {
			return fmt.Sprintf("version: %s\ngo: %s\nschema_version: %v\n",
				version, goVersion, m["schema_version"])
		}
	}
	if checks, ok := m["checks"].([]check); ok {
		var b strings.Builder
		fmt.Fprintf(&b, "ok: %v\n", m["ok"])
		for _, c := range checks {
			status := "ok"
			if !c.OK {
				status = "fail"
			}
			fmt.Fprintf(&b, "%s: %s (%s)\n", c.Name, status, c.Detail)
		}
		return b.String()
	}
	if m["adapter"] != nil && m["scenario"] != nil {
		return renderSimulation(m)
	}
	if missionID, ok := m["mission_id"].(string); ok {
		if events, ok := m["events"].([]mission.Event); ok {
			return renderEvents(missionID, events)
		}
		if order, ok := m["order"].([]string); ok {
			return renderDAG(missionID, m["valid"], order)
		}
	}
	if m["active"] != nil {
		attempts, _ := m["attempts"].([]store.Attempt)
		return renderAttempts("active", attempts)
	}
	if missionID, ok := m["mission_id"].(string); ok {
		if attempts, ok := m["attempts"].([]store.Attempt); ok {
			return renderAttempts("mission: "+missionID, attempts)
		}
		if taskID, ok := m["task_id"].(string); ok {
			ev, _ := m["event"].(mission.Event)
			return fmt.Sprintf("mission: %s\ntask: %s\nevent: %s\n",
				missionID, taskID, renderEvent(ev))
		}
	}
	if ms, ok := m["mission"].(mission.Mission); ok {
		if att, ok := m["attempt"].(store.Attempt); ok {
			var b strings.Builder
			b.WriteString(missionSummary(ms) + "\n")
			if outcome, ok := m["outcome"].(string); ok && outcome != "" {
				fmt.Fprintf(&b, "attempt: %d run_id=%s outcome=%s\n", att.Attempt, att.RunID, outcome)
			} else {
				b.WriteString(renderAttempt(att) + "\n")
			}
			if ws, ok := m["workspace"].(string); ok && ws != "" {
				fmt.Fprintf(&b, "workspace: %s (baseline %v)\n", ws, m["revision"])
			}
			if stdout, ok := m["stdout_path"].(string); ok && stdout != "" {
				fmt.Fprintf(&b, "stdout: %s\nstderr: %v\n", stdout, m["stderr_path"])
			}
			if ev, ok := m["event"].(mission.Event); ok {
				fmt.Fprintf(&b, "event: %s\n", renderEvent(ev))
			}
			return b.String()
		}
		if ev, ok := m["event"].(mission.Event); ok {
			return missionSummary(ms) + "\nevent: " + renderEvent(ev) + "\n"
		}
		return renderMission(ms)
	}
	return fmt.Sprintf("%v\n", m)
}

func missionSummary(m mission.Mission) string {
	line := fmt.Sprintf("mission: %s revision %d state %s", m.ID, m.Revision, m.State)
	if m.Reason != "" {
		line += " reason " + m.Reason
	}
	return line
}

func renderMission(m mission.Mission) string {
	var b strings.Builder
	fmt.Fprintf(&b, "mission: %s\n", m.ID)
	fmt.Fprintf(&b, "revision: %d\n", m.Revision)
	fmt.Fprintf(&b, "state: %s\n", m.State)
	if m.Reason != "" {
		fmt.Fprintf(&b, "reason: %s\n", m.Reason)
	}
	fmt.Fprintf(&b, "goal: %s\n", m.Goal.Statement)
	for _, c := range m.Goal.Criteria {
		fmt.Fprintf(&b, "criterion: %s: %s\n", c.ID, c.Statement)
	}
	return b.String()
}

func renderEvent(e mission.Event) string {
	line := fmt.Sprintf("#%d %s", e.Sequence, e.Type)
	if e.TaskID != "" {
		line += " task_id=" + e.TaskID
	}
	if e.RunID != "" {
		line += " run_id=" + e.RunID
	}
	if e.Attempt != 0 {
		line += fmt.Sprintf(" attempt=%d", e.Attempt)
	}
	return line
}

func renderEvents(missionID string, events []mission.Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "mission: %s events: %d\n", missionID, len(events))
	for _, e := range events {
		b.WriteString(renderEvent(e) + "\n")
	}
	return b.String()
}

func renderDAG(missionID string, valid any, order []string) string {
	text := "(none)"
	if len(order) > 0 {
		text = strings.Join(order, " ")
	}
	return fmt.Sprintf("mission: %s dag: valid=%v order: %s\n", missionID, valid, text)
}

func renderAttempt(a store.Attempt) string {
	status := "active"
	if a.EndedAt != nil {
		status = "finished"
	}
	line := fmt.Sprintf("attempt: %d run_id=%s status=%s", a.Attempt, a.RunID, status)
	if a.Outcome != "" {
		line += " outcome=" + string(a.Outcome)
	}
	if a.EndedAt != nil {
		line += fmt.Sprintf(" exit_code=%d", a.ExitCode)
		if a.Signal != 0 {
			line += fmt.Sprintf(" signal=%d", a.Signal)
		}
	}
	if a.PID != 0 {
		line += fmt.Sprintf(" pid=%d", a.PID)
	}
	if a.Workspace != "" {
		line += " workspace=" + a.Workspace
	}
	if a.Reason != "" {
		line += " reason=" + a.Reason
	}
	return line
}

func renderAttempts(scope string, attempts []store.Attempt) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s attempts: %d\n", scope, len(attempts))
	for _, a := range attempts {
		b.WriteString(renderAttempt(a) + "\n")
	}
	return b.String()
}

func renderCapabilities(c host.Capabilities) string {
	out := fmt.Sprintf("host: %s\nversion: %s\nlaunch: %s\nresume: %s\nstop: %s\nevent_stream: %s\n",
		c.Host, c.Version, c.Launch, c.Resume, c.Stop, c.EventStream)
	if c.Detail != "" {
		out += "detail: " + c.Detail + "\n"
	}
	return out
}

func renderSimulation(m map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "scenario: %v\nadapter: %v\n", m["scenario"], m["adapter"])
	if handle, ok := m["run"].(host.RunHandle); ok {
		fmt.Fprintf(&b, "run: %s attempt %d host %s\n", handle.RunID, handle.Attempt, handle.Host)
	}
	if outcome, ok := m["outcome"].(map[string]any); ok {
		fmt.Fprintf(&b, "outcome: %v", outcome["status"])
		if code, ok := outcome["exit_code"]; ok {
			fmt.Fprintf(&b, " exit_code=%v", code)
		}
		b.WriteString("\n")
	}
	if events, ok := m["events"].([]host.Event); ok {
		fmt.Fprintf(&b, "events: %d\n", len(events))
	}
	return b.String()
}

func renderIntegrationReview(v integration.Review) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Tree  %s\n", v.Tree)
	shown := make(map[string]bool)
	for _, edit := range v.Edits {
		action := "modify"
		oldMode, oldBlob, _ := strings.Cut(edit.Before, ":")
		newMode, newBlob, _ := strings.Cut(edit.After, ":")
		switch {
		case edit.Before == "absent":
			action = "add"
		case edit.After == "absent":
			action = "delete"
		case oldBlob == newBlob:
			action = "chmod"
		case oldMode != newMode:
			action = "modify+chmod"
		}
		fmt.Fprintf(&b, "%s  %s  %q  %s -> %s\n", action, edit.Task, edit.Path, edit.Before, edit.After)
		shown[edit.Path] = true
	}
	for _, path := range v.Files {
		if !shown[path] {
			fmt.Fprintf(&b, "change  %q\n", path)
		}
	}
	fmt.Fprintf(&b, "Approval  %s\n", v.Token)
	return b.String()
}
