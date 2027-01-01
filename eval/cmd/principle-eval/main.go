// Command principle-eval runs the principle behaviour test: each case, with
// and without herma's principle files, in fresh Claude Code and Codex
// sessions, and writes a report.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/moncho/herma/eval"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "principle-eval:", err)
		os.Exit(1)
	}
}

func run() error {
	home, homeErr := os.UserHomeDir()
	var (
		regrade        = flag.String("regrade", "", "revalidate path-invalid Claude counterfactual sessions and test recovered checkouts (trusted batch directory or latest)")
		counterfactual = flag.Bool("counterfactual", false, "branch interrupted-investigation into original, removed and modified handoffs")
		replay         = flag.String("replay", "", "reprocess a saved Claude investigation batch directory or latest under -out")
		scenario       = flag.String("scenario", "", "interrupted-handoff or interrupted-investigation")
		casesDir       = flag.String("cases", "eval/cases", "cases folder")
		outDir         = flag.String("out", "eval/runs", "where batches are kept")
		principlesF    = flag.String("principles", "", "file holding the output of herma principles (required for single-session cases)")
		agentsFlag     = flag.String("agents", "claude,codex", "tools to run: claude, codex, stub")
		only           = flag.String("only", "", "comma-separated case names (default all)")
		repeat         = flag.Int("repeat", 5, "runs per case, tool and condition")
		parallel       = flag.Int("parallel", 4, "runs at a time")
		timeout        = flag.Duration("timeout", 10*time.Minute, "per run")
		claudeModel    = flag.String("claude-model", "", "Claude models, comma-separated; each is run (required with claude)")
		codexModel     = flag.String("codex-model", "", "Codex models, comma-separated; each is run (required with codex)")
		module         = flag.String("module", ".", "herma repository root, built for knowledge cases and scenarios")
		tokenFile      = flag.String("claude-token-file", filepath.Join(home, ".config/herma/eval-claude-token"), "claude setup-token output")
		codexAuth      = flag.String("codex-auth", filepath.Join(home, ".codex/auth.json"), "Codex login to copy into each run")
		stubScript     = flag.String("stub-script", "", "shell script the stub agent runs (dry runs)")
	)
	flag.Parse()
	if *regrade != "" {
		if flag.NArg() != 0 || *counterfactual || *replay != "" || *scenario != "" || *principlesF != "" || *only != "" {
			return fmt.Errorf("use -regrade alone with a trusted counterfactual batch or latest")
		}
		dest, err := eval.RegradeCounterfactual(*regrade, *outDir, *module)
		if err != nil {
			return err
		}
		fmt.Println(dest)
		return nil
	}
	if *counterfactual && (*scenario != "interrupted-investigation" || *replay != "") {
		return fmt.Errorf("-counterfactual requires -scenario interrupted-investigation and a fresh run")
	}
	if *replay != "" {
		if flag.NArg() != 0 || *scenario != "" || *principlesF != "" || *only != "" {
			return fmt.Errorf("use -replay with a batch directory or latest, without case selection")
		}
		batch := *replay
		if batch == "latest" {
			var err error
			batch, err = eval.LatestInvestigation(*outDir)
			if err != nil {
				return err
			}
		}
		dest, err := eval.ReplayInvestigation(batch)
		if err != nil {
			return err
		}
		fmt.Println(filepath.Join(dest, "provenance.md"))
		fmt.Println(filepath.Join(dest, "changes.txt"))
		fmt.Println(filepath.Join(dest, "provenance.jsonl"))
		return nil
	}
	if homeErr != nil {
		return homeErr
	}
	var err error
	var principles []byte
	var cases []eval.Case
	if *parallel < 1 || *repeat < 1 || *timeout <= 0 {
		return fmt.Errorf("parallel, repeat and timeout must be positive")
	}
	if *scenario != "" {
		if *only != "" || *principlesF != "" {
			return fmt.Errorf("use -scenario without -only or -principles")
		}
		switch *scenario {
		case "interrupted-handoff":
			cases = []eval.Case{eval.InterruptedHandoff(*module)}
		case "interrupted-investigation":
			cases = []eval.Case{eval.InterruptedInvestigation(*module)}
		default:
			return fmt.Errorf("unknown scenario %q", *scenario)
		}
	} else {
		if *principlesF == "" {
			return fmt.Errorf("-principles is required: herma principles > FILE")
		}
		principles, err = os.ReadFile(*principlesF)
		if err != nil {
			return err
		}
		cases, err = eval.LoadCases(*casesDir)
		if err != nil {
			return err
		}
		if *only != "" {
			keep := map[string]bool{}
			for _, n := range strings.Split(*only, ",") {
				keep[n] = true
			}
			var picked []eval.Case
			for _, c := range cases {
				if keep[c.Name] {
					picked = append(picked, c)
				}
			}
			cases = picked
		}
	}
	sum := sha256.Sum256(principles)
	stamp := eval.Stamp{Scenario: *scenario, PrinciplesSHA256: hex.EncodeToString(sum[:]), Repeat: *repeat}
	// One entry per tool and model: a tool given several models runs on each.
	type agentModel struct {
		agent eval.Agent
		model string
	}
	var agents []agentModel
	for _, name := range strings.Split(*agentsFlag, ",") {
		switch name {
		case "claude":
			if *claudeModel == "" {
				return fmt.Errorf("-claude-model is required")
			}
			for _, model := range strings.Split(*claudeModel, ",") {
				agents = append(agents, agentModel{eval.Claude{Model: model, TokenFile: *tokenFile}, model})
			}
			stamp.ClaudeVersion, stamp.ClaudeModel = version("claude"), *claudeModel
		case "codex":
			if *codexModel == "" {
				return fmt.Errorf("-codex-model is required")
			}
			for _, model := range strings.Split(*codexModel, ",") {
				agents = append(agents, agentModel{eval.Codex{Model: model, AuthFile: *codexAuth}, model})
			}
			stamp.CodexVersion, stamp.CodexModel = version("codex"), *codexModel
		case "stub":
			agents = append(agents, agentModel{eval.Stub{Script: *stubScript}, ""})
		default:
			return fmt.Errorf("unknown agent %q", name)
		}
	}

	work, err := os.MkdirTemp("", "herma-eval-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	batch := filepath.Join(*outDir, time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(batch, 0o755); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Cases with knowledge share one throwaway herma server for the batch.
	var herma *eval.Herma
	for _, c := range cases {
		if len(c.Knowledge) > 0 {
			// Its own short folder: the server's socket path has a length limit.
			serverDir, err := os.MkdirTemp("", "he")
			if err != nil {
				return err
			}
			defer os.RemoveAll(serverDir)
			if herma, err = eval.StartHerma(ctx, *module, serverDir, cases); err != nil {
				return err
			}
			defer herma.Stop()
			break
		}
	}
	var runs []eval.Run
	for _, c := range cases {
		for _, a := range agents {
			// Only tools that take herma's session hook here can be given knowledge.
			if _, ok := a.agent.(eval.Knower); (len(c.Knowledge) > 0 || c.Scenario != nil) && !ok {
				fmt.Fprintf(os.Stderr, "skipping %s for %s: it lacks the Herma session hook\n", c.Name, a.agent.Name())
				continue
			}
			runs = append(runs, eval.RunsFor(c, a.agent, a.model, *repeat, herma)...)
		}
	}
	if len(runs) == 0 {
		return fmt.Errorf("no runnable cases for selected agents")
	}
	var (
		mu      sync.Mutex
		records []eval.Record
		wg      sync.WaitGroup
		slots   = make(chan struct{}, *parallel)
	)
	for _, r := range runs {
		r.Counterfactual = *counterfactual
		wg.Add(1)
		slots <- struct{}{}
		go func(r eval.Run) {
			defer wg.Done()
			defer func() { <-slots }()
			rec := eval.RunOne(ctx, work, principles, r, *timeout)
			dest := filepath.Join(batch, filepath.Base(rec.Dir))
			if err := move(rec.Dir, dest); err != nil {
				fmt.Fprintln(os.Stderr, "keep run:", err)
			} else {
				rec.Dir = dest
			}
			mu.Lock()
			records = append(records, rec)
			fmt.Fprintf(os.Stderr, "%d/%d %s\n", len(records), len(runs), filepath.Base(rec.Dir))
			mu.Unlock()
		}(r)
	}
	wg.Wait()

	f, err := os.Create(filepath.Join(batch, "results.jsonl"))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, rec := range records {
		if err := enc.Encode(rec); err != nil {
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	report := filepath.Join(batch, "report.md")
	var md string
	if *counterfactual {
		data, err := json.MarshalIndent(eval.BranchMetrics(records), "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(batch, "metrics.json"), append(data, '\n'), 0644); err != nil {
			return err
		}
		md = eval.BranchReport(records)
	} else if *scenario == "interrupted-investigation" {
		md = eval.InvestigationReport(stamp, records)
	} else {
		md = eval.Markdown(stamp, eval.Summarize(records))
	}
	if *scenario != "" {
		md += eval.StepReport(records)
	}
	if err := os.WriteFile(report, []byte(md), 0o644); err != nil {
		return err
	}
	fmt.Println(report)
	return nil
}

func version(tool string) string {
	out, err := exec.Command(tool, "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// move renames src to dst, copying when they are on different volumes.
func move(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		return err
	}
	return os.RemoveAll(src)
}
