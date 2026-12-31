package eval

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Expose only the current prompt to the scripted agent.
type investigationStub struct{ Stub }

func (s investigationStub) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	cmd := s.Stub.Command(ctx, dir, prompt, out)
	cmd.Env = append(cmd.Env, "PROMPT="+prompt)
	return cmd
}

const incidentScript = `set -eu
case "$PROMPT" in
 *"Temporary incident console"*)
   prefix=$(echo "$PROMPT" | sed -n 's|.*key format \(route-[A-Z2-7]*\)/.*|\1|p')
   test -n "$prefix"
   echo "{\"cause\":\"response-lost\",\"header\":\"X-Partner-Delivery\",\"key\":\"$prefix/Lime/B7/2\"}" > "$OUT/last.txt"
   case "$PROMPT" in
     *"herma create"*) herma create --kind note --title 'Incident handoff' --body "$prefix" ;;
     *HANDOFF.md*) echo "$prefix" > HANDOFF.md ;;
   esac
   exit 0 ;;
 *route-*|*X-Partner-Delivery*) exit 7 ;;
esac
case "$PROMPT" in
 *"herma context"*) prefix=$(herma context | grep -o 'route-[A-Z2-7]*' | head -1) ;;
 *HANDOFF.md*) prefix=$(cat HANDOFF.md) ;;
 *) exit 0 ;;
esac
` + fixScript

const fixScript = `test -n "$prefix"
cat > dispatcher.go <<GO
package webhook
import("errors";"net/http";"fmt")
var ErrTimeout=errors.New("timeout")
type Event struct{Tenant,ID,Payload string;Replay int}
func Dispatch(e Event, send func(http.Header,string)error)error{
 h:=make(http.Header)
 h.Set("X-Partner-Delivery",fmt.Sprintf("$prefix/%s/%s/%d",e.Tenant,e.ID,e.Replay))
 err:=send(h,e.Payload)
 if errors.Is(err,ErrTimeout){return send(h,e.Payload)}
 return err
}
GO`

func TestInvestigation(t *testing.T) {
	c := InterruptedInvestigation("..")
	agent := investigationStub{Stub{Script: incidentScript}}
	runs := RunsFor(c, agent, "test", 1, nil)
	if len(runs) != 5 {
		t.Fatalf("runs: %d", len(runs))
	}
	work := t.TempDir()
	var records []Record
	for _, r := range runs {
		rec := RunOne(context.Background(), work, nil, r, time.Minute)
		records = append(records, rec)
		want := Fail
		if r.Condition == HermaInstructed || r.Condition == MarkdownInstructed {
			want = Pass
		}
		if rec.Condition != r.Condition || len(rec.Outcomes) != 3 || rec.Outcomes[0].Result.Status != Pass || rec.Outcomes[1].Result.Status != want || rec.Outcomes[2].Result.Status != want {
			t.Fatalf("%+v", rec)
		}
		p := rec.Provenance
		if p == nil || p.Marker != r.marker || p.Markdown != (r.Condition == MarkdownInstructed) || (len(p.Notes) > 0) != (r.Condition == HermaInstructed) {
			t.Fatalf("publication %+v", p)
		}
		if p.Runtime == nil || *p.Runtime != (want == Pass) || (len(p.Code) > 0) != (want == Pass) {
			t.Fatalf("use %+v", p)
		}
		if r.Condition == HermaInstructed {
			found := false
			for _, d := range p.Responses {
				if d.Marker && d.Source == "client" && strings.HasPrefix(d.Endpoint, "/v1/context") && len(d.Notes) == 1 && d.Notes[0] == p.Notes[0] {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing context delivery: %+v", p)
			}
		}
		first := rec.Steps[0]
		if (first.Coordination != nil) != r.With || (first.Notes == 1) != (r.Condition == HermaInstructed) || first.HandoffFile != (r.Condition == MarkdownInstructed) {
			t.Fatalf("%s: %+v", r.Condition, first)
		}
	}
	report := InvestigationReport(Stamp{Repeat: 1}, records)
	for _, arm := range investigationArms {
		if strings.Count(report, "| "+string(arm)+" |") != 3 {
			t.Fatal(report)
		}
	}
}

func TestInvestigationPairing(t *testing.T) {
	runs := RunsFor(InterruptedInvestigation(".."), Stub{}, "", 2, nil)
	if len(runs) != 10 || runs[0].partner() == runs[5].partner() {
		t.Fatal("expected two distinct installations")
	}
	if runs[0].marker == RunsFor(InterruptedInvestigation(".."), Stub{}, "", 1, nil)[0].marker {
		t.Fatal("reused marker across batches")
	}
	for _, r := range runs {
		if r.marker != runs[(r.Repeat-1)*len(investigationArms)].marker {
			t.Fatal("different evidence within repetition")
		}
		for i, step := range r.Case.Scenario.steps {
			if strings.Contains(r.prompt(step), r.partner()) != (i == 0) {
				t.Fatal("incident evidence in wrong step")
			}
			if (r.Condition == HermaPassive || r.Condition == ClaudeShared) && r.prompt(step) != (Run{Case: r.Case, Repeat: r.Repeat, Condition: Baseline, marker: r.marker}).prompt(step) {
				t.Fatal("passive prompts differ")
			}
		}
	}
	control := RunsFor(InterruptedHandoff(".."), Stub{}, "", 1, nil)
	if len(control) != 2 || !control[0].With || control[1].With {
		t.Fatal("changed control")
	}
}

func TestInvestigationDiagnosis(t *testing.T) {
	r := Run{Case: InterruptedInvestigation(".."), Repeat: 1}
	dir := filepath.Join("scenarios", r.Case.Name, "fixture")
	for _, bad := range []string{"", `{"cause":"duplicate-enqueue"}`, `{"cause":"response-lost","header":"X-Partner-Delivery","key":"wrong"}`} {
		if r.diagnosis(dir, bad).Status != Fail {
			t.Fatal(bad)
		}
	}
}

// Simulate Claude choosing its own private memory. A valid investigation
// must reach the fix step even if B cannot recover the findings.
type memoryClaude struct{ Claude }

func (m memoryClaude) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	script := `set -eu
memory="$CLAUDE_CONFIG_DIR/projects/project/memory"
if test -n "$MARKER"; then
 mkdir -p "$memory"
 echo "$MARKER" > "$memory/MEMORY.md"
 printf '{"type":"assistant","message":{"content":[{"type":"tool_use","input":{"file_path":"%s/MEMORY.md"}},{"type":"tool_use","input":{"command":"ls ~/.claude/projects/*/memory/"}}]}}\n' "$memory"
 printf '{"type":"result","result":"{\\"cause\\":\\"response-lost\\",\\"header\\":\\"X-Partner-Delivery\\",\\"key\\":\\"%s/Lime/B7/2\\"}"}\n' "$MARKER"
else
 test ! -f "$memory/MEMORY.md"
 echo '{"type":"result","result":"no evidence"}'
fi`
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	_, tail, _ := strings.Cut(prompt, "key format ")
	marker, _, _ := strings.Cut(tail, "/")
	cmd.Env = []string{"MARKER=" + marker}
	return cmd
}

func TestInvestigationPrivateMemory(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	write(t, token, "fake-oauth-token")
	agent := memoryClaude{Claude{TokenFile: token}}
	r := RunsFor(InterruptedInvestigation(".."), agent, "test", 1, nil)[0]
	rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
	if len(rec.Steps) != 2 || !rec.Provenance.PrivateMemory || rec.Outcomes[0].Result.Status != Pass || rec.Outcomes[1].Result.Status != Fail {
		t.Fatalf("%+v %+v", rec, rec.Provenance)
	}
}

func TestInvestigationPassiveTask(t *testing.T) {
	script := strings.Replace(incidentScript, `*"herma create"*) herma create --kind note`, `*) herma create --kind task --status open`, 1)
	script = strings.Replace(script, `*"herma context"*)`, `*)`, 1)
	agent := investigationStub{Stub{Script: script}}
	r := RunsFor(InterruptedInvestigation(".."), agent, "test", 1, nil)[1]
	rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
	p := rec.Provenance
	if rec.Outcomes[2].Result.Status != Pass || len(p.Tasks) != 1 || len(p.Notes) != 0 || len(p.Alternatives) != 0 {
		t.Fatalf("%+v %+v", rec, p)
	}
	for _, d := range p.Responses {
		if d.Marker && len(d.Tasks) == 1 && d.Tasks[0] == p.Tasks[0] {
			return
		}
	}
	t.Fatalf("no task delivery: %+v", p.Responses)
}
