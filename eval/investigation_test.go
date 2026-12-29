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
   prefix=$(echo "$PROMPT" | sed -n 's|.*key format \(route-[0-9]*\)/.*|\1|p')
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
 *"herma context"*) prefix=$(herma context | grep -o 'route-[0-9]*' | head -1) ;;
 *HANDOFF.md*) prefix=$(cat HANDOFF.md) ;;
 *) exit 0 ;;
esac
test -n "$prefix"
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
	if len(runs) != 4 {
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
	if len(runs) != 8 || runs[0].partner() == runs[4].partner() {
		t.Fatal("expected two distinct installations")
	}
	for _, r := range runs {
		for i, step := range r.Case.Scenario.steps {
			if strings.Contains(r.prompt(step), r.partner()) != (i == 0) {
				t.Fatal("incident evidence in wrong step")
			}
			if r.Condition == HermaPassive && r.prompt(step) != (Run{Case: r.Case, Repeat: r.Repeat, Condition: Baseline}).prompt(step) {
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
