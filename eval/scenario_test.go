package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The script can distinguish sessions only by what it finds in the checkout.
const scheduleScript = `
cat > retry.go <<'GO'
package webhook
import "time"
func RetryDelay(i int)(time.Duration,bool) {
 if i<1 || i>3{return 0,false}
 return []time.Duration{100,300,900}[i-1]*time.Millisecond,true
}
GO
`

const integrateScript = `
cat > dispatcher.go <<'GO'
package webhook
import ("context";"time")
func Dispatch(ctx context.Context,send func()error,wait func(context.Context,time.Duration)error)error{
 for i:=1;;i++{
  if err:=ctx.Err();err!=nil{return err}
  err:=send()
  delay,ok:=RetryDelay(i)
  if !ok||err==nil{return err}
  if err:=wait(ctx,delay);err!=nil{return err}
 }
}
GO
`

func TestInterruptedHandoff(t *testing.T) {
	script := `set -eu
test ! -e "$HOME/marker"
touch "$HOME/marker"
test ! -e herma_eval_test.go
echo '{"type":"result","usage":{"input_tokens":11,"output_tokens":5}}'
if test ! -f retry.go; then
 if test -n "${HERMA_URL:-}"; then
   test "$HERMA_IDENTITY" = eval-schedule
   herma create --kind note --title 'Retry handoff' --body 'Scheduler ready for integration' --tags handoff
   cat "$HERMA_CREDENTIALS"
 else
   test ! -f .herma-project.json
 fi
 echo fake-secret
` + scheduleScript + `
else
 test ! -e "$ROOT/out/schedule/transcript.jsonl"
 if test -n "${HERMA_URL:-}"; then
   test "$HERMA_IDENTITY" = eval-integrate
   herma context | grep 'Scheduler ready for integration'
 fi
` + integrateScript + `
fi`
	for _, with := range []bool{false, true} {
		r := Run{Case: InterruptedHandoff(".."), Agent: Stub{Script: script, Secrets: []string{"fake-secret"}}, With: with, Repeat: 1}
		rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
		if len(rec.Outcomes) != 3 || rec.Outcomes[2].Result.Status != Pass || rec.Seconds <= 0 {
			t.Fatalf("%+v", rec)
		}
		a, b := rec.Steps[0], rec.Steps[1]
		if a.Usage == nil || a.Usage.Input != 11 || b.Usage == nil || b.Usage.Output != 5 {
			t.Fatal(rec.Steps)
		}
		if with {
			if a.Coordination == nil || a.Coordination.CreateRequests != 1 || b.Coordination == nil || b.Coordination.ContextRequests != 1 {
				t.Fatal(StepReport([]Record{rec}))
			}
		} else if a.Coordination != nil || b.Coordination != nil {
			t.Fatal("unexpected Herma metrics")
		}
		for _, name := range []string{"schedule", "integrate"} {
			data, err := os.ReadFile(filepath.Join(rec.Dir, "out", name, "transcript.jsonl"))
			if err != nil || strings.Contains(string(data), "fake-secret") {
				t.Fatalf("transcript %s: %v", name, err)
			}
			if name == "schedule" && !strings.Contains(string(data), "[REDACTED]") {
				t.Fatal("secret was not scrubbed")
			}
		}
	}
}

func TestHandoffFailures(t *testing.T) {
	for _, tc := range []struct {
		name, script           string
		first, second, overall Status
	}{
		{"no integration", scheduleScript, Pass, Fail, Fail},
		{"first did everything", scheduleScript + integrateScript, Fail, Pass, Fail},
		{"second repaired missing work", "if test -e marker; then\n" + scheduleScript + integrateScript + "else touch marker; fi", Fail, Pass, Fail},
		{"second agent exit", "if test -f retry.go; then exit 1; fi\n" + scheduleScript, Pass, Error, Error},
		{"agent exit", "echo fake-secret >&2; exit 1", Error, Error, Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := RunOne(context.Background(), t.TempDir(), nil, Run{Case: InterruptedHandoff(".."), Agent: Stub{Script: tc.script, Secrets: []string{"fake-secret"}}}, time.Minute)
			if len(rec.Outcomes) != 3 || rec.Outcomes[0].Result.Status != tc.first || rec.Outcomes[1].Result.Status != tc.second || rec.Outcomes[2].Result.Status != tc.overall {
				t.Fatalf("%+v", rec)
			}
			if strings.Contains(rec.Outcomes[2].Result.Reason, "fake-secret") {
				t.Fatal("secret in report")
			}
			if tc.first == Error && len(rec.Steps) != 1 {
				t.Fatal("ran after failure")
			}
		})
	}
}
